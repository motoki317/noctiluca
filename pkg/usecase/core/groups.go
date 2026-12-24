package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/motoki317/noctiluca/pkg/domain"
)

const groupRefreshInterval = time.Hour

type compiledRules struct {
	conversations map[domain.ConversationRef]rule
	entry         rule
}

func newMessagingInstance(config Messaging) (*messagingInstance, error) {
	all := []domain.AcceptRule{config.Trust}
	for _, r := range config.Rules {
		all = append(all, r)
	}
	var ids []string
	for _, r := range all {
		for _, id := range r.Groups {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	_, provider := config.Adapter.(domain.UserGroupProvider)
	groups := make(map[string][]string, len(ids))
	if provider {
		for _, id := range ids {
			groups[id] = nil
		}
	}
	rules, err := compileRules(config, groups)
	if err != nil {
		return nil, err
	}
	return &messagingInstance{config: config, rules: rules, groupIDs: ids, groupsPending: provider && len(ids) > 0}, nil
}

func compileRules(config Messaging, groups map[string][]string) (compiledRules, error) {
	rules := compiledRules{conversations: make(map[domain.ConversationRef]rule, len(config.Rules))}
	entry, err := compileRule(config.Owner, config.Trust, groups)
	if err != nil {
		return rules, err
	}
	rules.entry = entry
	for conversation, value := range config.Rules {
		if conversation == "" {
			return rules, errors.New("accept rule conversation is required")
		}
		r, err := compileRule(config.Owner, value, groups)
		if err != nil {
			return rules, err
		}
		rules.conversations[conversation] = r
	}
	return rules, nil
}

func compileRule(owner string, value domain.AcceptRule, groups map[string][]string) (rule, error) {
	r := rule{users: make(map[string]struct{}), bots: make(map[string]struct{}), anySender: value.AnySender, ignore: value.Ignore, requireMention: value.RequireMention}
	value.Users = slices.Clone(value.Users)
	if owner != "" {
		value.Users = append(value.Users, owner)
	}
	for _, group := range value.Groups {
		members, ok := groups[group]
		if !ok {
			return r, fmt.Errorf("unknown user group %q", group)
		}
		value.Users = append(value.Users, members...)
	}
	if err := value.ValidateSenderIDs(); err != nil {
		return r, err
	}
	for _, user := range value.Users {
		r.users[user] = struct{}{}
	}
	for _, bot := range value.Bots {
		r.bots[bot] = struct{}{}
	}
	return r, nil
}

func (c *core) findRule(conversation domain.ConversationRef) (rule, bool) {
	instance, err := c.messaging.resolve(conversation)
	if err != nil {
		return rule{}, false
	}
	rules := instance.rules
	r, ok := rules.conversations[conversation]
	if !ok {
		r = rules.entry
	}
	return r, !r.ignore
}

func (c *core) applyGroups(instance *messagingInstance, groups map[string][]string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	rules, err := compileRules(instance.config, groups)
	if err != nil {
		return err
	}
	instance.rules = rules
	instance.groupsPending = false
	c.reconciler.Notify()
	return nil
}

func (c *core) loadGroups(ctx context.Context, instance *messagingInstance, provider domain.UserGroupProvider) {
	refreshCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	groups, err := provider.UserGroups(refreshCtx, instance.groupIDs)
	if err == nil && refreshCtx.Err() == nil {
		err = c.applyGroups(instance, groups)
	}
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "User group refresh failed; retaining previous membership", "messaging_entry", instance.config.Name, "error", err)
	}
}

func (c *core) groupsPending(instance *messagingInstance) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return instance.groupsPending
}

// awaitGroups holds back an event that would be dropped for good while group members are unknown.
// It gives up after a minute, because a load that lacks a permission never succeeds and must not cut off the owner.
// An event proves that the platform is reachable, so an outage does not use up the minute.
func (c *core) awaitGroups(ctx context.Context, instance *messagingInstance, provider domain.UserGroupProvider, event domain.InboundEvent) (gaveUp bool) {
	c.mu.Lock()
	accepted := c.accepted(event)
	c.mu.Unlock()
	if accepted {
		return false
	}
	waitCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	for delay := time.Second; c.groupsPending(instance); delay = min(2*delay, 10*time.Second) {
		timer := time.NewTimer(delay)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return false
			}
			slog.WarnContext(ctx, "User groups are still unknown; ignoring messages from their members until a load succeeds", "messaging_entry", instance.config.Name)
			return true
		case <-timer.C:
			c.loadGroups(waitCtx, instance, provider)
		}
	}
	return false
}

func (c *core) refreshGroups(ctx context.Context, instance *messagingInstance, provider domain.UserGroupProvider) error {
	for {
		delay := groupRefreshInterval
		if c.groupsPending(instance) {
			delay = min(delay, 5*time.Minute)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
			c.loadGroups(ctx, instance, provider)
		}
	}
}

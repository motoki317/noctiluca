package main

import (
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/spf13/viper"

	"github.com/motoki317/noctiluca/pkg/domain"
	"github.com/motoki317/noctiluca/pkg/infrastructure/discord"
	"github.com/motoki317/noctiluca/pkg/infrastructure/mcpclient"
	"github.com/motoki317/noctiluca/pkg/infrastructure/repository"
	"github.com/motoki317/noctiluca/pkg/infrastructure/slack"
	"github.com/motoki317/noctiluca/pkg/infrastructure/traq"
	"github.com/motoki317/noctiluca/pkg/usecase/reconcile"
)

type secretRef struct {
	Env  string `mapstructure:"env"`
	File string `mapstructure:"file"`
	// Absorb unknown keys so the UnmarshalExact error cannot echo a token pasted as a key.
	Unknown map[string]any `mapstructure:",remain"`
}

func (s secretRef) read(required bool) (string, error) {
	if s.Env != "" && s.File != "" {
		return "", errors.New("choose env or file, not both")
	}
	var value string
	if s.Env != "" {
		value = os.Getenv(s.Env)
	}
	if s.File != "" {
		data, err := os.ReadFile(s.File)
		if err != nil {
			return "", errors.New("cannot read token file")
		}
		value = string(data)
	}
	value = strings.TrimSpace(value)
	if value == "" && (required || s.Env != "" || s.File != "") {
		return "", errors.New("token source is missing or empty")
	}
	if strings.ContainsAny(value, " \t\r\n") {
		return "", errors.New("token contains whitespace")
	}
	return value, nil
}

type trustConfig struct {
	Users  []string `mapstructure:"users"`
	Groups []string `mapstructure:"groups"`
	Bots   []string `mapstructure:"bots"`
}

func (t *trustConfig) rule() domain.AcceptRule {
	if t == nil {
		return domain.AcceptRule{AnySender: true}
	}
	return domain.AcceptRule{Users: t.Users, Groups: t.Groups, Bots: t.Bots}
}

type overrideConfig struct {
	ID             string       `mapstructure:"id"`
	Ignore         bool         `mapstructure:"ignore"`
	RequireMention *bool        `mapstructure:"require_mention"`
	Trust          *trustConfig `mapstructure:"trust"`
}

func (o overrideConfig) rule(entry messagingConfig) domain.AcceptRule {
	if o.Trust != nil {
		entry.Trust = o.Trust
	}
	if o.RequireMention != nil {
		entry.RequireMention = *o.RequireMention
	}
	r := entry.rule()
	r.Ignore = o.Ignore
	return r
}

type messagingConfig struct {
	Name  string `mapstructure:"name"`
	Type  string `mapstructure:"type"`
	Owner string `mapstructure:"owner"`
	Slack struct {
		AppToken  secretRef `mapstructure:"app_token"`
		BotToken  secretRef `mapstructure:"bot_token"`
		UserToken secretRef `mapstructure:"user_token"`
	} `mapstructure:"slack"`
	Discord struct {
		Token secretRef `mapstructure:"token"`
	} `mapstructure:"discord"`
	TraQ struct {
		Origin      string    `mapstructure:"origin"`
		AccessToken secretRef `mapstructure:"access_token"`
	} `mapstructure:"traq"`
	Trust          *trustConfig     `mapstructure:"trust"`
	RequireMention bool             `mapstructure:"require_mention"`
	Overrides      []overrideConfig `mapstructure:"overrides"`
}

func (c messagingConfig) rule() domain.AcceptRule {
	r := c.Trust.rule()
	r.RequireMention = c.RequireMention
	return r
}

func (c *messagingConfig) tokenRefs() []*secretRef {
	return []*secretRef{&c.Slack.AppToken, &c.Slack.BotToken, &c.Slack.UserToken, &c.Discord.Token, &c.TraQ.AccessToken}
}

type messagingTokens struct {
	Slack           slack.Config
	DiscordToken    string
	TraQAccessToken string
}

type mcpServerConfig struct {
	mcpclient.ServerConfig `mapstructure:",squash"`
	ClientSecretRef        secretRef `mapstructure:"client_secret"`
}

type Config struct {
	Rest struct {
		Cron string `mapstructure:"cron"`
		TZ   string `mapstructure:"tz"`
	} `mapstructure:"rest"`
	Messaging []messagingConfig `mapstructure:"messaging"`
	Model     struct {
		Type        string   `mapstructure:"type"`
		AutoInstall *bool    `mapstructure:"auto_install"`
		Workdir     string   `mapstructure:"workdir"`
		Command     []string `mapstructure:"command"`
		Daybreak    bool     `mapstructure:"daybreak"`
		Name        string   `mapstructure:"name"`
	} `mapstructure:"model"`
	Memory struct {
		Dir string `mapstructure:"dir"`
	} `mapstructure:"memory"`
	Database repository.Config `mapstructure:"database"`
	Events   struct {
		Listen string    `mapstructure:"listen"`
		Token  secretRef `mapstructure:"token"`
	} `mapstructure:"events"`
	Heartbeat struct {
		Interval time.Duration `mapstructure:"interval"`
		Enabled  bool          `mapstructure:"enabled"`
	} `mapstructure:"heartbeat"`
	MCPServers []mcpServerConfig `mapstructure:"mcp_servers"`
	Log        struct {
		Level string `mapstructure:"level"`
	} `mapstructure:"log"`
	logLevel slog.Level
}

type labeledTokenRef struct {
	ref         *secretRef
	formatError string
}

func (c *Config) tokenRefs() []labeledTokenRef {
	var refs []labeledTokenRef
	for i := range c.Messaging {
		formatError := fmt.Sprintf("invalid config: messaging entry %d: write each token as a map with one key: env (an environment variable name) or file (a path)", i+1)
		for _, ref := range c.Messaging[i].tokenRefs() {
			refs = append(refs, labeledTokenRef{ref: ref, formatError: formatError})
		}
	}
	for i := range c.MCPServers {
		refs = append(refs, labeledTokenRef{
			ref:         &c.MCPServers[i].ClientSecretRef,
			formatError: fmt.Sprintf("invalid config: MCP server entry %d: write client_secret as a map with one key: env (an environment variable name) or file (a path)", i+1),
		})
	}
	return append(refs, labeledTokenRef{
		ref:         &c.Events.Token,
		formatError: "invalid config: write events.token as a map with one key: env (an environment variable name) or file (a path)",
	})
}

func (c Config) mcpServerConfigs() []mcpclient.ServerConfig {
	var servers []mcpclient.ServerConfig
	for _, config := range c.MCPServers {
		servers = append(servers, config.ServerConfig)
	}
	return servers
}

func loadConfig(path string) (Config, error) {
	return loadConfigFile(path, false)
}

func loadConfigFile(path string, modelOnly bool) (Config, error) {
	v := viper.New()
	v.SetConfigType("yaml")
	for key, value := range map[string]any{
		"log.level": "INFO", "database.path": "noctiluca.db", "memory.dir": "memory",
		"heartbeat.enabled": true, "heartbeat.interval": "1h",
		"rest.cron": "0 4 * * *", "rest.tz": "UTC",
	} {
		v.SetDefault(key, value)
	}
	if path == "" {
		v.SetConfigFile("config.yaml")
	} else {
		v.SetConfigFile(path)
	}
	if err := v.ReadInConfig(); err != nil && (path != "" || !errors.Is(err, os.ErrNotExist)) {
		var parseError viper.ConfigParseError
		if errors.As(err, &parseError) {
			return Config{}, errors.New("invalid config: expected a YAML mapping")
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	if modelOnly {
		model := v.Get("model")
		v = viper.New()
		v.Set("model", model)
	}
	modelType := v.GetString("model.type")
	cli, ok := modelCLIs[modelType]
	if !ok {
		return Config{}, errors.New("model.type must be one of " + strings.Join(slices.Sorted(maps.Keys(modelCLIs)), ", "))
	}
	entries, err := validateConfigShape(v, cli.Command)
	if err != nil {
		return Config{}, err
	}
	v.SetDefault("model.command", cli.Command)
	var config Config
	if err := v.UnmarshalExact(&config); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	if v.IsSet("model.daybreak") && config.Model.Type != "codex" {
		return Config{}, errors.New("model.daybreak requires model.type codex")
	}
	if config.Model.Type == "opencode" && config.Model.Name != "" {
		provider, model, _ := strings.Cut(config.Model.Name, "/")
		if strings.TrimSpace(provider) == "" || strings.TrimSpace(model) == "" {
			return Config{}, errors.New("opencode model.name must be provider/model")
		}
	} else if config.Model.Name != "" && config.Model.Type != "agy" {
		return Config{}, errors.New("model.name requires model.type agy or opencode; for other types, set the model in model.command")
	}
	if modelOnly {
		return config, nil
	}
	validateTrust := func(fields map[string]any, location string) error {
		if trust, present := fields["trust"]; present && trust == nil {
			return fmt.Errorf("invalid config: %s.trust cannot be null: omit trust (entries accept any sender, overrides inherit the entry rule) or use trust: {} for the owner only", location)
		}
		return nil
	}
	for i, instance := range config.Messaging {
		entry, _ := entries[i].(map[string]any)
		if err := validateTrust(entry, fmt.Sprintf("messaging entry %d", i+1)); err != nil {
			return Config{}, err
		}
		overrides, _ := entry["overrides"].([]any)
		for j, override := range instance.Overrides {
			fields, _ := overrides[j].(map[string]any)
			if override.Ignore && len(fields) > 2 {
				return Config{}, fmt.Errorf("invalid config: messaging entry %d overrides[%d] ignore: true permits only id and ignore", i+1, j)
			}
			if err := validateTrust(fields, fmt.Sprintf("messaging entry %d overrides[%d]", i+1, j)); err != nil {
				return Config{}, err
			}
		}
	}
	if err := config.logLevel.UnmarshalText([]byte(config.Log.Level)); err != nil {
		return Config{}, errors.New("invalid log.level: use DEBUG, INFO, WARN, or ERROR, optionally followed by a numeric offset")
	}
	dir, err := filepath.Abs(filepath.Dir(v.ConfigFileUsed()))
	if err != nil {
		return Config{}, err
	}
	absolute := func(path string) string {
		if path == "" || filepath.IsAbs(path) {
			return path
		}
		return filepath.Join(dir, path)
	}
	config.Database.Path = absolute(config.Database.Path)
	config.Memory.Dir = absolute(config.Memory.Dir)
	config.Model.Workdir = absolute(config.Model.Workdir)
	if config.Model.Workdir == "" {
		config.Model.Workdir = filepath.Join(filepath.Dir(config.Database.Path), "work")
	}
	for _, token := range config.tokenRefs() {
		if len(token.ref.Unknown) != 0 {
			return Config{}, errors.New(token.formatError)
		}
		token.ref.File = absolute(token.ref.File)
	}
	for i, server := range config.MCPServers {
		ref := server.ClientSecretRef
		if server.ClientID == "" && (ref.Env != "" || ref.File != "") {
			return Config{}, fmt.Errorf("invalid config: MCP server entry %d: client_secret requires client_id", i+1)
		}
	}
	if strings.ContainsRune(config.Model.Command[0], filepath.Separator) {
		config.Model.Command[0] = absolute(config.Model.Command[0])
	}
	return config, mcpclient.Validate(config.mcpServerConfigs())
}

func validateConfigShape(v *viper.Viper, defaultCommand []string) ([]any, error) {
	if raw := v.Get("model.auto_install"); raw != nil || slices.Contains(v.AllKeys(), "model.auto_install") {
		if _, ok := raw.(bool); !ok {
			return nil, errors.New("model.auto_install must be a boolean")
		}
	}
	if raw := v.Get("model.command"); raw != nil || slices.Contains(v.AllKeys(), "model.command") {
		invalid := errors.New("model.command must be a non-empty list of strings starting with an executable, such as:\n" +
			// Block style, like the docs, so users can paste it into the config.
			"model:\n  type: " + defaultCommand[0] + "\n  command:\n    - " + strings.Join(defaultCommand, "\n    - "))
		command, ok := raw.([]any)
		if !ok || len(command) == 0 {
			return nil, invalid
		}
		for i, arg := range command {
			value, ok := arg.(string)
			if !ok {
				return nil, fmt.Errorf("model.command[%d] must be a string; quote it", i)
			}
			if i == 0 && value == "" {
				return nil, invalid
			}
		}
	}
	rawMessaging := v.Get("messaging")
	entries, list := rawMessaging.([]any)
	if rawMessaging != nil && !list {
		return nil, errors.New("invalid config: messaging must be a list of entries")
	}
	for i, raw := range entries {
		entry, _ := raw.(map[string]any)
		if _, mapping := entry["overrides"].(map[string]any); mapping {
			return nil, fmt.Errorf("invalid config: messaging entry %d overrides must be a list", i+1)
		}
		for _, platform := range []string{"slack", "discord", "traq"} {
			if _, present := entry[platform]; present && entry["type"] != platform {
				return nil, fmt.Errorf("invalid config: messaging entry %d has %s settings but a different type", i+1, platform)
			}
		}
	}
	return entries, nil
}

type runSettings struct {
	tokens      []messagingTokens
	eventsToken string
	jobs        []domain.Schedule
}

func (c Config) prepareRun() (*runSettings, error) {
	tokens, err := c.validateRun()
	if err != nil {
		return nil, err
	}
	var eventsToken string
	if c.Events.Listen != "" {
		eventsToken, err = c.Events.Token.read(true)
		if err != nil {
			return nil, fmt.Errorf("events.token: %w", err)
		}
	}
	for _, instance := range c.Messaging {
		if instance.Type == "discord" {
			if _, err := discord.ParseOwnerID(instance.Owner); err != nil {
				return nil, fmt.Errorf("messaging.%s: %w", instance.Name, err)
			}
		}
		if err := instance.validateTrust(); err != nil {
			return nil, fmt.Errorf("messaging entry %q: %w", instance.Name, err)
		}
	}
	var jobs []domain.Schedule
	if c.Heartbeat.Enabled {
		jobs = append(jobs, domain.Schedule{Name: domain.HeartbeatSchedule, Cron: "@every " + c.Heartbeat.Interval.String(), TZ: "UTC"})
	}
	jobs = append(jobs, domain.Schedule{Name: domain.RestSchedule, Cron: c.Rest.Cron, TZ: c.Rest.TZ})
	for _, job := range jobs {
		if _, err := reconcile.NextRun(job); err != nil {
			return nil, err
		}
	}
	return &runSettings{tokens: tokens, eventsToken: eventsToken, jobs: jobs}, nil
}

func (c Config) validateRun() ([]messagingTokens, error) {
	if len(c.Messaging) == 0 {
		return nil, errors.New("messaging requires at least one entry")
	}
	names := map[string]bool{}
	for _, instance := range c.Messaging {
		if !domain.ValidMessagingName(instance.Name) || names[instance.Name] {
			return nil, errors.New("messaging names must be unique and match ^[a-z][a-z0-9_]*$")
		}
		names[instance.Name] = true
		if strings.TrimSpace(instance.Owner) == "" {
			return nil, fmt.Errorf("messaging.%s.owner is required", instance.Name)
		}
	}
	if c.Memory.Dir == "" || c.Database.Path == "" {
		return nil, errors.New("memory.dir and database.path are required")
	}
	if c.Heartbeat.Interval <= 0 {
		return nil, errors.New("heartbeat.interval must be positive")
	}
	if c.Events.Listen != "" {
		_, port, err := net.SplitHostPort(c.Events.Listen)
		number, numberErr := strconv.ParseUint(port, 10, 16)
		if err != nil || numberErr != nil || number == 0 {
			return nil, errors.New("events.listen must be <host>:<port>, with port 1 through 65535")
		}
	}
	if err := reconcile.ValidateCron(c.Rest.Cron); err != nil {
		return nil, err
	}
	tokens := make([]messagingTokens, len(c.Messaging))
	for i, instance := range c.Messaging {
		seen := map[string]bool{}
		for _, override := range instance.Overrides {
			if override.ID == "" || strings.ContainsAny(override.ID, ": \t\r\n") || seen[override.ID] {
				return nil, fmt.Errorf("messaging.%s.overrides require unique channel IDs", instance.Name)
			}
			seen[override.ID] = true
		}
		type tokenField struct {
			name     string
			source   secretRef
			target   *string
			required bool
		}
		var fields []tokenField
		switch instance.Type {
		case "slack":
			if err := instance.validateSlackIDs(); err != nil {
				return nil, err
			}
			fields = []tokenField{
				{"app_token", instance.Slack.AppToken, &tokens[i].Slack.AppToken, true},
				{"bot_token", instance.Slack.BotToken, &tokens[i].Slack.BotToken, true},
				{"user_token", instance.Slack.UserToken, &tokens[i].Slack.UserToken, false},
			}
		case "discord":
			if err := instance.validateDiscordIDs(); err != nil {
				return nil, err
			}
			fields = []tokenField{{"token", instance.Discord.Token, &tokens[i].DiscordToken, true}}
		case "traq":
			if err := traq.ValidateOrigin(instance.TraQ.Origin); err != nil {
				return nil, fmt.Errorf("messaging.%s.traq.origin %w", instance.Name, err)
			}
			if err := instance.validateTraQIDs(); err != nil {
				return nil, err
			}
			fields = []tokenField{{"access_token", instance.TraQ.AccessToken, &tokens[i].TraQAccessToken, true}}
		default:
			return nil, fmt.Errorf("messaging.%s.type must be slack, discord, or traq", instance.Name)
		}
		for _, field := range fields {
			value, err := field.source.read(field.required)
			if err != nil {
				return nil, fmt.Errorf("messaging.%s.%s.%s: %w", instance.Name, instance.Type, field.name, err)
			}
			*field.target = value
		}
	}
	return tokens, nil
}

func (c messagingConfig) validateTrust() error {
	if err := c.Trust.rule().ValidateSenderIDs(); err != nil {
		return err
	}
	for _, override := range c.Overrides {
		if err := override.Trust.rule().ValidateSenderIDs(); err != nil {
			return err
		}
	}
	return nil
}

var slackConversationIDPattern = regexp.MustCompile(`^[CDG][A-Z0-9]+$`)

func (c messagingConfig) validateSlackIDs() error {
	for i, override := range c.Overrides {
		if !slackConversationIDPattern.MatchString(override.ID) {
			return fmt.Errorf("messaging.%s.overrides[%d].id must be a Slack channel ID matching %s", c.Name, i, slackConversationIDPattern)
		}
	}
	return nil
}

func (c messagingConfig) validateDiscordIDs() error {
	for i, override := range c.Overrides {
		id, err := strconv.ParseUint(override.ID, 10, 64)
		if err != nil || id == 0 || strconv.FormatUint(id, 10) != override.ID {
			return fmt.Errorf("messaging.%s.overrides[%d].id must be a Discord numeric ID", c.Name, i)
		}
	}
	return nil
}

func (c messagingConfig) validateTraQIDs() error {
	fields := map[string][]string{"owner": {c.Owner}}
	addTrust := func(prefix string, trust *trustConfig) {
		if trust == nil {
			return
		}
		fields[prefix+"users"] = trust.Users
		fields[prefix+"groups"] = trust.Groups
		fields[prefix+"bots"] = trust.Bots
	}
	addTrust("trust.", c.Trust)
	for i, override := range c.Overrides {
		prefix := fmt.Sprintf("overrides[%d].", i)
		fields[prefix+"id"] = []string{override.ID}
		addTrust(prefix+"trust.", override.Trust)
	}
	for field, ids := range fields {
		for _, id := range ids {
			parsed, err := uuid.Parse(id)
			if err != nil || parsed.String() != id {
				return fmt.Errorf("messaging.%s.%s must contain UUIDs in lowercase canonical form", c.Name, field)
			}
		}
	}
	return nil
}

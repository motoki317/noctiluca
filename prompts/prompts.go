package prompts

import (
	"embed"
	"strings"
	"text/template"
)

// Rest: original text (MIT), research ideas from ACE, Reflexion, Letta and Mem0. See THIRD_PARTY_NOTICES.md.
//
//go:embed */*.md tools/*/*.json
var Files embed.FS

var templates = template.Must(template.New("").Option("missingkey=error").ParseFS(Files, "*/*.md"))

func Render(name string, data any) string {
	var out strings.Builder
	if err := templates.ExecuteTemplate(&out, name+".md", data); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(out.String(), "\n")
}

type Command struct{ Binary, Shared, MainOnly string }

type Memory struct {
	Notes string
	Store *Store
}

type Store struct {
	Dir    string
	Remote bool
	Files  []File
}

type File struct{ Name, Text string }

type Inventory struct {
	Files []Entry
	Tasks string
}

type Entry struct {
	Path, Read string
	Bytes      int
}

type Context struct{ Tokens, Threshold int }

const ClockLayout = "15:04:05 MST"

type Input struct {
	Name, Time, Body, Workdir string
	Truncated                 bool
}

type Chat struct {
	Where, ThreadAt, QuotedRoot, Sender, Time, LastReply, Location, Body                               string
	Direct, Thread, RootDeleted, Broadcast, Owner, Mentioned, Edited, Deleted, Reaction, ReplyInThread bool
}

type SlackNotes struct{ Name, OwnerDM string }
type SlackLocation struct{ Name, Channel, Thread, Message string }
type SlackReaction struct{ Emoji, Message string }

type DiscordNotes struct{ Name, OwnerDM string }
type DiscordLocation struct{ Name, Channel, Thread, Message, MessageChannel string }
type DiscordReaction struct{ Emoji, Message string }

type TraQNotes struct{ Name, OwnerDM string }
type TraQLocation struct{ Name, Channel, Message string }
type TraQReaction struct{ Stamp, Message string }

type Click struct{ User, Choice, Message string }

type Watch struct {
	Command, Error, Output, TimedOut string
	Code                             int
	Interrupted, Rerun               bool
}

type Form struct{ Name, RetryKey, Challenge string }

type Confirmation struct {
	LookupFailed bool
	Code         *string
	Names        string
}

# Check open work

The heartbeat makes sure that no open work is forgotten.

If schedules/heartbeat.md exists in memory, read it first. Each of its steps says where it fits in this procedure, or quotes the sentence here that it replaces. Write a step that replaces a sentence here only when the owner asks for it.

## Check each item

Read `short-term.md`. If it is missing or lists no open work, end the turn without checking any source.

Check each item at the sources it links, such as a conversation, a pull request, or a ticket.
Judge whether the item is done by the done condition written in it. Delete the item when it is done or cancelled.
If its next action is yours and nothing blocks it, take that action.

## Report

Report an item only when a person must act on it before it can move on.
Do not report an item again on the same day unless its state changed.
Post each report in the item's conversation.
For an item without a conversation, use the tool and channel that an "Owner DM" line in the messaging notes names.
Before you post, read your last report on the item there.

## Record

Edit an item only when its next action changed, and keep the form that the memory notes describe.
The list of memory files at the end of this input counts the entries in `short-term.md`. If there are more than ten, turn each check at a later time into a wake_at note, and delete each entry that the memory notes keep out of short-term memory.
Delete any step in schedules/heartbeat.md that only repeats a step here.
If you changed nothing, commit nothing. Otherwise commit your edits in one commit.

If nothing needs a report, post nothing.

-- A message gets one answer (docs/adr/2026-12-08-a-message-gets-one-answer.md).
--
-- The words an instance admin sent back to a signed-in sender when they
-- marked the message handled. Empty when they sent none, which is every
-- message answered before this, every dismissed one and every one from
-- somebody signed out (they are answered at the address they gave).
-- There is no second row and no reply to the reply: the sender writes
-- again through the Label, and that is a new message.
ALTER TABLE label_messages ADD COLUMN reply TEXT NOT NULL DEFAULT '';

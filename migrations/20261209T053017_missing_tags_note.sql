-- A suggestion can name a word the list lacks
-- (docs/adr/2026-12-09-a-suggestion-can-name-a-word-the-list-lacks.md).
--
-- Free text from the person suggesting a listing, for the instance admin
-- who reviews it: the tag they looked for and could not find. It is a note,
-- not a tag: nothing reads it but the review queue, it never reaches the
-- tags table, and it is cleared when the review ends either way, the way
-- suggested_feed_url is. Empty for every suggestion that names none.
ALTER TABLE nodes ADD COLUMN missing_tags TEXT NOT NULL DEFAULT '';

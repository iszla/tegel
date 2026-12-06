-- Search matches this lowercased copy of title and text. Go fills it with
-- full Unicode case folding; SQLite's LOWER folds ASCII only.
ALTER TABLE blog_posts ADD COLUMN search_text TEXT NOT NULL DEFAULT '';

-- Best effort for existing posts (ASCII only on SQLite); a post's next
-- save or publish fills it properly.
UPDATE blog_posts SET search_text = LOWER(title) || ' ' || LOWER(body_text);

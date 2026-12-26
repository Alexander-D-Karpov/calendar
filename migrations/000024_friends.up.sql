-- One row per direction: (user_id, friend_id) says what friend_id may see of user_id.
-- Both rows exist for as long as the friendship does; 'none' keeps it without showing anything.
CREATE TABLE friendships (
    user_id     uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    friend_id   uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    detail      text NOT NULL DEFAULT 'busy',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, friend_id),
    CONSTRAINT friendships_self_check CHECK (user_id <> friend_id),
    CONSTRAINT friendships_detail_check CHECK (detail IN ('none', 'busy', 'titles', 'full'))
);

CREATE INDEX friendships_friend_idx ON friendships (friend_id);

-- Calendars are listed one by one, so a calendar created later is never shown by accident.
CREATE TABLE friendship_calendars (
    user_id      uuid NOT NULL,
    friend_id    uuid NOT NULL,
    calendar_id  uuid NOT NULL,
    PRIMARY KEY (user_id, friend_id, calendar_id),
    CONSTRAINT friendship_calendars_friendship_fkey FOREIGN KEY (user_id, friend_id)
        REFERENCES friendships (user_id, friend_id) ON DELETE CASCADE,
    CONSTRAINT friendship_calendars_calendar_fkey FOREIGN KEY (calendar_id, user_id)
        REFERENCES calendars (id, owner_id) ON DELETE CASCADE
);

CREATE INDEX friendship_calendars_calendar_idx ON friendship_calendars (calendar_id);

CREATE TABLE friend_invites (
    id          uuid PRIMARY KEY,
    owner_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    email       citext,
    to_user_id  uuid REFERENCES users (id) ON DELETE CASCADE,
    label       text NOT NULL DEFAULT '',
    token_hash  bytea NOT NULL,
    token_enc   bytea NOT NULL,
    detail      text NOT NULL DEFAULT 'busy',
    created_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL,
    CONSTRAINT friend_invites_id_owner_key UNIQUE (id, owner_id),
    CONSTRAINT friend_invites_token_hash_key UNIQUE (token_hash),
    CONSTRAINT friend_invites_label_check CHECK (char_length(label) <= 254),
    CONSTRAINT friend_invites_detail_check CHECK (detail IN ('none', 'busy', 'titles', 'full'))
);

CREATE UNIQUE INDEX friend_invites_owner_email_idx ON friend_invites (owner_id, email) WHERE email IS NOT NULL;
CREATE UNIQUE INDEX friend_invites_owner_user_idx ON friend_invites (owner_id, to_user_id) WHERE to_user_id IS NOT NULL;
CREATE INDEX friend_invites_email_idx ON friend_invites (email) WHERE email IS NOT NULL;
CREATE INDEX friend_invites_to_user_idx ON friend_invites (to_user_id) WHERE to_user_id IS NOT NULL;

CREATE TABLE friend_invite_calendars (
    invite_id    uuid NOT NULL,
    calendar_id  uuid NOT NULL,
    owner_id     uuid NOT NULL,
    PRIMARY KEY (invite_id, calendar_id),
    CONSTRAINT friend_invite_calendars_invite_fkey FOREIGN KEY (invite_id, owner_id)
        REFERENCES friend_invites (id, owner_id) ON DELETE CASCADE,
    CONSTRAINT friend_invite_calendars_calendar_fkey FOREIGN KEY (calendar_id, owner_id)
        REFERENCES calendars (id, owner_id) ON DELETE CASCADE
);

CREATE INDEX friend_invite_calendars_calendar_idx ON friend_invite_calendars (calendar_id);

-- Guests hang off the event or the series master; an override shares its master's guests.
CREATE TABLE event_guests (
    event_id     uuid NOT NULL REFERENCES events (id) ON DELETE CASCADE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status       text NOT NULL DEFAULT 'wait',
    invited_at   timestamptz NOT NULL DEFAULT now(),
    answered_at  timestamptz,
    PRIMARY KEY (event_id, user_id),
    CONSTRAINT event_guests_status_check CHECK (status IN ('wait', 'yes', 'no'))
);

CREATE INDEX event_guests_user_idx ON event_guests (user_id, event_id);

-- An event somebody without an account added through a share link.
CREATE TABLE event_requests (
    event_id     uuid PRIMARY KEY REFERENCES events (id) ON DELETE CASCADE,
    share_id     uuid REFERENCES share_links (id) ON DELETE SET NULL,
    name         text NOT NULL,
    email        text NOT NULL DEFAULT '',
    note         text NOT NULL DEFAULT '',
    status       text NOT NULL DEFAULT 'wait',
    created_at   timestamptz NOT NULL DEFAULT now(),
    answered_at  timestamptz,
    CONSTRAINT event_requests_name_check CHECK (char_length(name) BETWEEN 1 AND 100),
    CONSTRAINT event_requests_email_check CHECK (char_length(email) <= 254),
    CONSTRAINT event_requests_note_check CHECK (char_length(note) <= 2000),
    CONSTRAINT event_requests_status_check CHECK (status IN ('wait', 'yes', 'no'))
);

CREATE INDEX event_requests_share_idx ON event_requests (share_id, created_at DESC);

ALTER TABLE share_links ADD COLUMN allow_events boolean NOT NULL DEFAULT false;

ALTER TABLE changes DROP CONSTRAINT changes_entity_check;
ALTER TABLE changes ADD CONSTRAINT changes_entity_check CHECK (
    entity IN ('event', 'todo', 'calendar', 'list', 'share', 'subscription', 'import', 'duplicate', 'settings', 'sync', 'friend')
);

-- One event now reminds several people, so a delivery is per person.
ALTER TABLE reminder_deliveries DROP CONSTRAINT reminder_deliveries_pkey;
ALTER TABLE reminder_deliveries ADD PRIMARY KEY (entity, entity_id, occurrence_at, minutes_before, owner_id);

-- Every writer goes through this: the web form, a drag, the API, undo and Google sync. Moving an
-- event asks its guests again, and any change refreshes the pages they have open.
CREATE FUNCTION events_guests_sync() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path FROM CURRENT
AS $$
DECLARE
    root uuid := coalesce(NEW.series_id, NEW.id);
    op   text := 'update';
    area tstzrange := NEW.span;
BEGIN
    IF NOT EXISTS (SELECT 1 FROM event_guests g WHERE g.event_id = root) THEN
        RETURN NULL;
    END IF;
    IF TG_OP = 'UPDATE' THEN
        area := range_merge(OLD.span, NEW.span);
        IF NEW.deleted_at IS NOT NULL THEN
            op := 'delete';
        ELSIF OLD.deleted_at IS NULL AND NEW.series_id IS NULL
            AND (NEW.start_at, NEW.end_at, NEW.start_date, NEW.end_date)
                IS DISTINCT FROM (OLD.start_at, OLD.end_at, OLD.start_date, OLD.end_date) THEN
            UPDATE event_guests SET status = 'wait', answered_at = NULL WHERE event_id = root;
        END IF;
    END IF;
    INSERT INTO changes (owner_id, entity, entity_id, op, span)
        SELECT g.user_id, 'friend', root, op, area FROM event_guests g WHERE g.event_id = root ORDER BY g.user_id;
    RETURN NULL;
END
$$;

CREATE TRIGGER events_guests_sync
    AFTER INSERT OR UPDATE ON events
    FOR EACH ROW EXECUTE FUNCTION events_guests_sync();

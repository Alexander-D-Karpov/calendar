DROP TRIGGER IF EXISTS events_guests_sync ON events;
DROP FUNCTION IF EXISTS events_guests_sync();

DELETE FROM reminder_deliveries a USING reminder_deliveries b
    WHERE a.entity = b.entity AND a.entity_id = b.entity_id AND a.occurrence_at = b.occurrence_at
      AND a.minutes_before = b.minutes_before AND a.owner_id > b.owner_id;
ALTER TABLE reminder_deliveries DROP CONSTRAINT reminder_deliveries_pkey;
ALTER TABLE reminder_deliveries ADD PRIMARY KEY (entity, entity_id, occurrence_at, minutes_before);

DELETE FROM changes WHERE entity = 'friend';
ALTER TABLE changes DROP CONSTRAINT changes_entity_check;
ALTER TABLE changes ADD CONSTRAINT changes_entity_check CHECK (
    entity IN ('event', 'todo', 'calendar', 'list', 'share', 'subscription', 'import', 'duplicate', 'settings', 'sync')
);

ALTER TABLE share_links DROP COLUMN allow_events;

DROP TABLE IF EXISTS event_requests;
DROP TABLE IF EXISTS event_guests;
DROP TABLE IF EXISTS friend_invite_calendars;
DROP TABLE IF EXISTS friend_invites;
DROP TABLE IF EXISTS friendship_calendars;
DROP TABLE IF EXISTS friendships;

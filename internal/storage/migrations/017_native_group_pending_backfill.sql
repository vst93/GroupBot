-- Older 016 writers treated non-targeted group events as permanent exclusions.
-- They were never submitted to this Session, so preserving them as pending is safe.
UPDATE native_message_deliveries
SET state='pending', exclusion=''
WHERE exclusion='not_selected' AND run_id IS NULL AND attempt=0;

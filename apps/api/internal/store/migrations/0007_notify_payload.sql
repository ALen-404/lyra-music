-- pg_notify caps its payload at 8000 bytes, and this trigger embedded the whole
-- error column in it.
--
-- APIError.Raw is deliberately untruncated, and the bodies it carries are read
-- up to a megabyte, so a provider that dies with a Python traceback — or an
-- LYRA_ACESTEP_URL pointed at the Gradio web UI, which answers /release_task
-- with a full HTML document — produced an error longer than the limit. The
-- UPDATE that recorded the failure then raised inside the trigger and rolled
-- back, so the failure was never written at all: the row stayed running, the
-- browser sat on a spinner until the reaper, and the message that would have
-- explained the misconfiguration was discarded. Three attempts later the user
-- had paid three times and been told only "worker did not finish within the
-- lease".
--
-- The payload is a hint that something changed; every client re-reads the row
-- when a generation reaches a terminal state, so truncating here loses nothing.
create or replace function lyra_notify_generation() returns trigger as $$
begin
    perform pg_notify(
        'lyra_generation',
        json_build_object(
            'id', new.id,
            'status', new.status,
            'progress', new.progress,
            'message', new.message,
            'error', left(new.error, 3000),
            'audioKey', new.audio_key,
            'durationSec', new.duration_sec
        )::text
    );
    return new;
end;
$$ language plpgsql;

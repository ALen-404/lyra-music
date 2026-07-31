-- Lyra initial schema.
--
-- Design note: a clip REFERENCES audio, it does not own it. One generation can
-- appear on the timeline many times with different trims. Adding that
-- indirection now is one column; adding it later is a migration plus a rewrite
-- of the editor.

create extension if not exists "pgcrypto";

create table projects (
    id         uuid primary key default gen_random_uuid(),
    name       text        not null,
    bpm        integer     not null default 120,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

create table tracks (
    id         uuid primary key default gen_random_uuid(),
    project_id uuid        not null references projects (id) on delete cascade,
    name       text        not null,
    position   integer     not null default 0,
    volume     real        not null default 1.0,
    pan        real        not null default 0.0,
    muted      boolean     not null default false,
    soloed     boolean     not null default false,
    created_at timestamptz not null default now()
);
create index tracks_project_idx on tracks (project_id, position);

create table generations (
    id           uuid primary key default gen_random_uuid(),
    project_id   uuid references projects (id) on delete set null,
    prompt       text        not null,
    lyrics       text        not null default '',
    provider     text        not null,
    model        text        not null,
    params       jsonb       not null default '{}'::jsonb,
    status       text        not null default 'queued',
    progress     real        not null default 0,
    message      text        not null default '',
    error        text,
    audio_key    text,
    duration_sec real,
    attempt      integer     not null default 0,
    -- Queue bookkeeping. Kept on the row instead of a separate jobs table:
    -- one job type, and it keeps the SKIP LOCKED claim a single statement.
    locked_at    timestamptz,
    created_at   timestamptz not null default now(),
    updated_at   timestamptz not null default now(),
    constraint generations_status_check
        check (status in ('queued', 'running', 'succeeded', 'failed', 'canceled'))
);
-- Supports the worker's claim query: oldest queued row first.
create index generations_claim_idx on generations (status, created_at)
    where status in ('queued', 'running');
create index generations_project_idx on generations (project_id, created_at desc);

create table clips (
    id            uuid primary key default gen_random_uuid(),
    track_id      uuid        not null references tracks (id) on delete cascade,
    generation_id uuid references generations (id) on delete set null,
    audio_key     text        not null,
    -- Where the clip sits on the timeline.
    start_sec     real        not null default 0,
    -- Where playback starts inside the source audio (trim-in).
    offset_sec    real        not null default 0,
    duration_sec  real        not null,
    gain          real        not null default 1.0,
    created_at    timestamptz not null default now()
);
create index clips_track_idx on clips (track_id, start_sec);

-- Progress fan-out. A single API-side listener subscribes to this channel and
-- distributes to connected SSE clients, so N browser tabs cost one connection.
create or replace function lyra_notify_generation() returns trigger as $$
begin
    perform pg_notify(
        'lyra_generation',
        json_build_object(
            'id', new.id,
            'status', new.status,
            'progress', new.progress,
            'message', new.message,
            'error', new.error,
            'audioKey', new.audio_key,
            'durationSec', new.duration_sec
        )::text
    );
    return new;
end;
$$ language plpgsql;

create trigger generations_notify
    after insert or update of status, progress, message, error, audio_key
    on generations
    for each row
execute function lyra_notify_generation();

-- The take record.
--
-- Until now a generation recorded what was asked for but not what was done: no
-- seed, no link to the take it came from, and nowhere to put what the provider
-- reported back. That made every generation unreproducible and threw away the
-- one thing Lyra is uniquely positioned to keep.
--
-- The lineage columns ship with the seed column deliberately. They are one idea,
-- and splitting them would cost two migrations to do one thing.

alter table generations
    -- Minted by Lyra before dispatch, never by the provider, so the value is
    -- known even when a backend declines to report the seed it used.
    add column seed bigint,
    -- The take this one was rolled from. Null for a first roll.
    add column parent_id uuid references generations (id) on delete set null,
    -- Takes requested together share a batch. Multiple takes are multiple rows,
    -- not one job returning several files: Replicate has no batch parameter.
    add column batch_id uuid,
    -- What the provider said it actually did — its own seed, the prompt its
    -- planner rewrote, detected tempo and key, the model that really ran.
    -- Free-form because every backend reports a different shape.
    add column meta jsonb not null default '{}'::jsonb;

-- Grouping a batch under the prompt that produced it is the common read.
create index generations_batch_idx on generations (batch_id, created_at)
    where batch_id is not null;

create index generations_parent_idx on generations (parent_id)
    where parent_id is not null;

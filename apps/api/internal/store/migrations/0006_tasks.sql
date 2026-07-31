-- Acting on a take: extending it, repainting a span of it, or re-performing it
-- under a new description.
--
-- source_id is separate from parent_id on purpose. parent_id records "this was
-- rolled from that" — same recipe, new seed. source_id records "this was made
-- out of that", which is a different relationship: the source's audio is an
-- input, and deleting it would leave a take nobody can explain.

alter table generations
    add column task text not null default 'generate',
    add column source_id uuid references generations (id) on delete set null,
    add column range_start_sec real,
    add column range_end_sec real,
    add constraint generations_task_check
        check (task in ('generate', 'extend', 'repaint', 'cover'));

create index generations_source_idx on generations (source_id)
    where source_id is not null;

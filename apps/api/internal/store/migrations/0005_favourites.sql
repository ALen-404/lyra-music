-- Generating several takes per click means disk grows about N times faster
-- than anyone's mental model of "songs I made". Favourites are how a person
-- says which of those to keep when pruning the rest.

alter table generations
    add column favourite boolean not null default false;

-- Supports "everything except the ones I starred", which is the only prune
-- worth offering: it is the one nobody regrets.
create index generations_favourite_idx on generations (favourite)
    where favourite;

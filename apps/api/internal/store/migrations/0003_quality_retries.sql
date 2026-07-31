-- A take that comes back silent or truncated is worth one more roll, but only
-- one: on a metered provider every retry spends the user's money, and a model
-- that produced silence twice is telling you something.
--
-- Counted separately from `attempt`, which covers transient failures like a
-- dropped connection. Those two budgets should not consume each other.

alter table generations
    add column quality_retries integer not null default 0;

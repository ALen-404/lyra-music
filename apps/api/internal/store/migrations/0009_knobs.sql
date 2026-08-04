-- What was asked for beyond the prompt and the seed.
--
-- strength is how far from the source the take was allowed to travel, 0 to 1.
-- Null is not zero: null means the model's own default was left alone, zero
-- means someone asked it to stay as close as it could. A take whose record
-- cannot tell those apart cannot be rolled again honestly.
--
-- avoid is the negative prompt. Empty rather than null, because "" and "no
-- opinion" are the same thing here and one representation is enough.
alter table generations
  add column strength double precision,
  add column avoid text not null default '';

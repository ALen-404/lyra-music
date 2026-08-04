-- What was asked for about the singing.
--
-- instrumental is a request, not a description: a take that came back without
-- vocals because the model felt like it is a different fact from one that was
-- asked to have none. Defaulting false keeps every existing row honest — none
-- of them asked.
--
-- vocal_language is empty rather than null for the same reason avoid is: "" and
-- "no opinion" are the same thing here, and one representation is enough.
alter table generations
  add column instrumental boolean not null default false,
  add column vocal_language text not null default '';

-- What a take was expected to cost, in USD, recorded when it was queued.
--
-- Stored rather than derived on read, unlike the error hint: a catalogue price
-- is a fact about a moment. Deriving it later would silently rewrite history
-- every time an upstream price changed.
--
-- Null means the price was not known — which is honest and common, since
-- provider pricing is published on a web page rather than an API. Nothing
-- should present a null as zero.

alter table generations
    add column cost_estimate_usd numeric(10, 5);

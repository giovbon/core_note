-- The previous default of 20% suppressed weak but useful semantic matches.
-- Reset only values equal to the old default; other explicit preferences remain.
UPDATE app_settings
SET value = 0
WHERE key = 'hybrid_search_semantic_floor_percent'
  AND value = 20;

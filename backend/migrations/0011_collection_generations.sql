-- 首次交接时才登记原代次，未启用的旧来源保留原有断点和快照。
CREATE TABLE collection_generations (
  source_id TEXT NOT NULL REFERENCES log_sources(id),
  generation TEXT NOT NULL CHECK(length(generation) BETWEEN 1 AND 64),
  ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
  previous_generation TEXT,
  previous_end_offset INTEGER,
  previous_anchor_hash TEXT,
  PRIMARY KEY(source_id, generation),
  UNIQUE(source_id, ordinal),
  UNIQUE(source_id, previous_generation),
  FOREIGN KEY(source_id, previous_generation) REFERENCES collection_generations(source_id, generation),
  CHECK(
    (ordinal = 0 AND previous_generation IS NULL AND previous_end_offset IS NULL AND previous_anchor_hash IS NULL)
    OR (ordinal > 0 AND previous_generation IS NOT NULL AND previous_generation <> generation
        AND previous_end_offset IS NOT NULL AND previous_end_offset >= 0
        AND previous_anchor_hash IS NOT NULL AND length(previous_anchor_hash) = 64)
  )
);
CREATE TRIGGER collection_generations_sequence BEFORE INSERT ON collection_generations
WHEN NEW.ordinal > 0 AND NOT EXISTS (
  SELECT 1 FROM collection_generations
  WHERE source_id=NEW.source_id AND generation=NEW.previous_generation AND ordinal=NEW.ordinal-1
)
BEGIN SELECT RAISE(ABORT, 'nonconsecutive generation'); END;
CREATE TRIGGER collection_generations_no_update BEFORE UPDATE ON collection_generations BEGIN SELECT RAISE(ABORT, 'immutable generation'); END;
CREATE TRIGGER collection_generations_no_delete BEFORE DELETE ON collection_generations BEGIN SELECT RAISE(ABORT, 'immutable generation'); END;
CREATE TRIGGER collection_batches_sealed BEFORE INSERT ON collection_batches
WHEN EXISTS (SELECT 1 FROM collection_generations WHERE source_id=NEW.source_id AND previous_generation=NEW.generation)
BEGIN SELECT RAISE(ABORT, 'sealed generation'); END;

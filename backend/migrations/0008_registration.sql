ALTER TABLE users ADD COLUMN registration_pending INTEGER NOT NULL DEFAULT 0 CHECK(registration_pending IN (0, 1));
CREATE INDEX users_registration_pending ON users(registration_pending, created_at);

-- Série é uma obra como filme: reaproveita movies, titles, genres, tags, lists,
-- queue e user_movies. O que ela tem de diferente são temporadas e episódios.

ALTER TABLE movies ADD COLUMN media_type TEXT NOT NULL DEFAULT 'movie';
ALTER TABLE movies ADD CONSTRAINT movies_media_type_check CHECK (media_type IN ('movie', 'series'));

CREATE TABLE seasons (
    series_id BIGINT NOT NULL REFERENCES movies(id) ON DELETE CASCADE,
    number INT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    air_date DATE,
    episode_count INT NOT NULL DEFAULT 0,
    PRIMARY KEY (series_id, number)
);

-- Episódio é identificado por (série, temporada, número): não precisa de id
-- próprio e o par natural evita joins extras.
CREATE TABLE episodes (
    series_id BIGINT NOT NULL REFERENCES movies(id) ON DELETE CASCADE,
    season INT NOT NULL,
    number INT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    air_date DATE,
    runtime INT,
    overview TEXT,
    PRIMARY KEY (series_id, season, number)
);

CREATE TABLE user_episodes (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    series_id BIGINT NOT NULL REFERENCES movies(id) ON DELETE CASCADE,
    season INT NOT NULL,
    number INT NOT NULL,
    watched_at TIMESTAMPTZ,
    rating INT,
    review TEXT,
    review_spoiler BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (user_id, series_id, season, number)
);

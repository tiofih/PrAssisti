CREATE EXTENSION IF NOT EXISTS unaccent;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE users (
    id BIGSERIAL PRIMARY KEY,
    username TEXT NOT NULL UNIQUE,
    locale TEXT NOT NULL DEFAULT 'pt-BR',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE movies (
    id BIGSERIAL PRIMARY KEY,
    tmdb_id BIGINT UNIQUE,
    imdb_id TEXT,
    original_title TEXT NOT NULL,
    original_language TEXT,
    production_countries TEXT[] NOT NULL DEFAULT '{}',
    release_year INT,
    runtime INT,
    overview_pt TEXT,
    overview_en TEXT,
    poster_path TEXT,
    backdrop_path TEXT,
    file_path TEXT UNIQUE,
    file_hash TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX movies_year_idx ON movies (release_year);
CREATE INDEX movies_title_trgm_idx ON movies USING gin (original_title gin_trgm_ops);

CREATE TABLE movie_titles (
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    locale TEXT NOT NULL,
    title TEXT NOT NULL,
    PRIMARY KEY (movie_id, locale)
);

CREATE TABLE genres (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE movie_genres (
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    genre_id BIGINT REFERENCES genres(id) ON DELETE CASCADE,
    PRIMARY KEY (movie_id, genre_id)
);

CREATE TABLE people (
    id BIGSERIAL PRIMARY KEY,
    tmdb_id BIGINT UNIQUE,
    name TEXT NOT NULL
);

CREATE TABLE credits (
    id BIGSERIAL PRIMARY KEY,
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    person_id BIGINT REFERENCES people(id) ON DELETE CASCADE,
    role TEXT NOT NULL CHECK (role IN ('actor', 'director', 'writer')),
    character TEXT
);

CREATE TABLE user_movies (
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'watching', 'watched', 'dropped')),
    rating SMALLINT CHECK (rating BETWEEN 1 AND 10),
    review TEXT,
    review_spoiler BOOLEAN NOT NULL DEFAULT false,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, movie_id)
);

CREATE TABLE plays (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    watched_on DATE NOT NULL,
    location TEXT
);

CREATE TABLE lists (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL
);

CREATE TABLE list_items (
    list_id BIGINT REFERENCES lists(id) ON DELETE CASCADE,
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    position INT NOT NULL,
    PRIMARY KEY (list_id, movie_id)
);

CREATE TABLE tags (
    id BIGSERIAL PRIMARY KEY,
    name TEXT NOT NULL UNIQUE
);

CREATE TABLE movie_tags (
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    tag_id BIGINT REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (movie_id, tag_id)
);

CREATE TABLE queue_items (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT REFERENCES users(id) ON DELETE CASCADE,
    movie_id BIGINT REFERENCES movies(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('current', 'backup')),
    position INT NOT NULL
);

CREATE TABLE import_jobs (
    id BIGSERIAL PRIMARY KEY,
    source TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE import_items (
    id BIGSERIAL PRIMARY KEY,
    job_id BIGINT REFERENCES import_jobs(id) ON DELETE CASCADE,
    raw_title TEXT NOT NULL,
    year INT,
    matched_movie_id BIGINT REFERENCES movies(id),
    status TEXT NOT NULL DEFAULT 'pending'
);

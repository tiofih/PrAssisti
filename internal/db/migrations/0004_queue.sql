ALTER TABLE queue_items
    ADD CONSTRAINT queue_items_user_movie_unique UNIQUE (user_id, movie_id);

CREATE INDEX queue_items_order_idx ON queue_items (user_id, kind, position);

-- A photo is the evidence of a single observation: the herbarium would
-- otherwise count the same sighting twice.
CREATE UNIQUE INDEX uq_observations_photo
    ON observations(photo_id)
    WHERE photo_id IS NOT NULL;

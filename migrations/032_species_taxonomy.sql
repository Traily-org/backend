-- Full taxonomic classification of a species, and its identifiers in the
-- reference databases it is imported from (TRA-87): GBIF taxon key and INPN
-- CD_NOM (TAXREF). The family already exists since 021.
ALTER TABLE species
    ADD COLUMN kingdom TEXT,
    ADD COLUMN phylum TEXT,
    ADD COLUMN class_name TEXT,
    ADD COLUMN order_name TEXT,
    ADD COLUMN genus TEXT,
    ADD COLUMN gbif_taxon_key BIGINT
        CONSTRAINT species_gbif_taxon_key_unique UNIQUE,
    ADD COLUMN inpn_cd_nom INTEGER
        CONSTRAINT species_inpn_cd_nom_unique UNIQUE;

CREATE INDEX idx_species_common_name
    ON species(lower(common_name));

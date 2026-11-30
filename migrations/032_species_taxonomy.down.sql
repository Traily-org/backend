DROP INDEX idx_species_common_name;

ALTER TABLE species
    DROP COLUMN kingdom,
    DROP COLUMN phylum,
    DROP COLUMN class_name,
    DROP COLUMN order_name,
    DROP COLUMN genus,
    DROP COLUMN gbif_taxon_key,
    DROP COLUMN inpn_cd_nom;

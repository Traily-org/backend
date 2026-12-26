# Sources du référentiel d'espèces

`species.csv` est généré par `task species:fetch` : ne pas le modifier à la main. Dernière
génération : 26/12/2026, 800 plantes.

## Données et licences

- **TAXREF**, référentiel taxonomique de l'INPN, pour les noms français et les identifiants
  `CD_NOM` : Gargominy O., UAR PatriNat (OFB, MNHN, CNRS, IRD), TAXREF, licence
  [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), <https://doi.org/10.48580/d4f9>.
  Il est lu à travers GBIF (jeu de données `0e61f8fe-7d25-4f81-ada7-d970bbb2c6d6`).
- **GBIF** (<https://www.gbif.org>), pour la classification, l'identifiant `gbif_taxon_key` et le
  nombre d'observations, qui sert seulement à choisir les plantes.

La licence CC BY 4.0 demande de citer TAXREF là où ses données sont montrées, donc dans
l'application.

## Choix des plantes

Les 800 plantes vasculaires (arbres, fleurs, herbes, fougères) les plus observées en France
métropolitaine depuis 1990, d'après les données GBIF sous licence CC0 ou CC BY 4.0, sans les
jardins botaniques ni les fossiles. Une plante absente de TAXREF ou sans nom français est
écartée. TAXREF donne parfois un nom français par territoire : celui de métropole est préféré.

`include.txt` liste des plantes gardées quel que soit leur rang, comme celles que l'IA sait
reconnaître.

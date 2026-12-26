# traily - backend

## Architecture

Architecture hexagonale minimaliste : le domaine ne dépend d'aucun framework, les
détails techniques (HTTP, DB, config, ...) vivent en périphérie et dépendent du
domaine, jamais l'inverse.

```
cmd/                        # point d'entrée, wiring uniquement
internal/
  domain/                   # logique métier pure (entités + services), zéro dépendance externe
    user/
  adapters/                 # adapters primaires (driving) : déclenchent le domaine
    http/                   # routes Gin, handlers, DTOs de réponse
  infrastructure/           # adapters secondaires (driven) : implémentent les ports du domaine
    postgres/               # connexion DB + requêtes SQL (embarquées via go:embed)
  config/                   # chargement de la configuration (variables d'env, defaults)
migrations/                 # scripts SQL de création/évolution du schéma
```

- `domain/` définit les entités et la logique métier. Il ignore Gin, JSON, HTTP, et
  toute dépendance technique.
- `adapters/http/` (primaire, "driving") traduit les requêtes HTTP en appels au
  domaine, et le résultat du domaine en réponse JSON (DTOs séparés des entités).
- `infrastructure/` (secondaire, "driven") contient les implémentations concrètes
  des interfaces définies par le domaine pour parler à l'extérieur : base de
  données, cache, API tierces, etc. Le domaine dépend d'une interface, jamais de
  ce package directement — c'est `infrastructure/` qui dépend du domaine.
  `infrastructure/postgres/` embarque ses requêtes SQL via `go:embed` (dossier
  `queries/`) plutôt que de les écrire en dur dans le code Go.
- `cmd/main.go` assemble tout : config, connexion DB, implémentations
  d'infrastructure, service de domaine, handler, serveur.

Pour ajouter une nouvelle ressource : une entité + un service dans `domain/`, un
repository dans `infrastructure/`, un handler + ses routes dans `adapters/http/`,
rien d'autre à toucher.

## Démarrer le projet

### Prérequis

- Docker + Docker Compose

### Configuration

Copier le fichier d'exemple puis l'ajuster si besoin :

```sh
cp .env.example .env
```

Renseigner ensuite `JWT_SECRET` et `JWT_REFRESH_SECRET`, laissés vides dans l'exemple. Ce
sont deux chaînes aléatoires à générer soi-même : l'API refuse de démarrer si l'une fait
moins de 32 octets ou si les deux sont identiques. Lancer cette commande une fois pour
chaque variable :

```sh
openssl rand -hex 32
```

Ces valeurs restent dans `.env`, qui n'est pas versionné. Les changer invalide les tokens
déjà émis.

Renseigner aussi les variables du stockage objet, laissées vides dans l'exemple. Garage
impose le format des identifiants : `S3_ACCESS_KEY` est `GK` suivi de 24 caractères
hexadécimaux, les trois autres sont 64 caractères hexadécimaux.

```sh
echo "S3_ACCESS_KEY=GK$(openssl rand -hex 12)"
echo "S3_SECRET_KEY=$(openssl rand -hex 32)"
echo "GARAGE_RPC_SECRET=$(openssl rand -hex 32)"
echo "GARAGE_ADMIN_TOKEN=$(openssl rand -hex 32)"
```

### Lancer en dev

```sh
task docker:dev
```

Ça build et lance l'API (avec hot-reload via `air`), une base PostgreSQL, un Adminer et le
stockage objet. L'API est disponible sur `http://localhost:8080`, Adminer sur
`http://localhost:8082` et l'API S3 sur `http://localhost:3900`. Adminer n'est pas sur le
port 8081, pris par le serveur de dev Expo du client : les deux stacks tournent ensemble.

### Stockage objet

Les photos sont stockées dans un stockage compatible S3. En dev, c'est
[Garage](https://garagehq.deuxfleurs.fr/), qui remplace MinIO, dont les images Docker ne
sont plus publiées.

Au démarrage, `garage-init` crée le bucket `S3_BUCKET` et la clé `S3_ACCESS_KEY`, la seule
autorisée à lire et écrire dans ce bucket. Le bucket est privé : aucune requête anonyme n'y
accède, et la clé ne peut ni créer, ni supprimer, ni rendre public un bucket. Pour le
vérifier, stack lancée :

```sh
task docker:storage:check
```

Les photos ne passent pas par l'API. Le client appelle `POST /api/v1/photos` avec le
type (`image/jpeg`, `image/png`, `image/webp` ou `image/heic`) et la taille exacte du
fichier (10 Mo au plus). L'API enregistre une photo en attente et renvoie une URL
présignée, valable 15 minutes, liée à ce type et à cette taille. Le client envoie le
fichier directement au stockage avec cette URL et les en-têtes fournis, puis appelle
`POST /api/v1/photos/{id}/confirm`. Les fichiers sont rangés sous
`photos/<id utilisateur>/<id photo>.<extension>` : la convention de nommage et ses raisons
sont décrites dans [`docs/storage.md`](docs/storage.md).

Les URLs présignées pointent vers `S3_PUBLIC_URL`, l'adresse du stockage vue par le
client. Sur un téléphone physique, remplacer `localhost` par l'IP de la machine sur le
réseau local.

À la confirmation, l'API envoie la photo au service d'identification d'espèces (dépôt
IA, `IA_IDENTIFY_URL`) et renvoie sa réponse dans le champ `identification`. Le champ
vaut `null` si l'IA n'est pas configurée ou ne répond pas : la photo reste confirmée.
Seule la requête qui confirme la photo appelle l'IA ; une nouvelle confirmation renvoie
la photo avec `identification: null`.

Pour la version web de l'app, lister son origine dans `CORS_ALLOWED_ORIGINS`. L'API
l'utilise pour ses propres réponses, et `garage-init` pour autoriser l'envoi depuis le
navigateur vers le bucket. La clé de l'API n'a pas le droit de modifier le bucket :
`init.sh` passe par une clé propriétaire temporaire, supprimée aussitôt. Après un
changement, relancer `docker compose up garage-init`. `task docker:storage:check` vérifie
que la première origine de la liste peut envoyer un fichier au bucket depuis un
navigateur, et qu'une autre origine ne le peut pas.

### Documentation de l'API

Les endpoints sont décrits en OpenAPI 3.1 dans
`internal/adapters/http/openapi.yaml`, servi par l'API sur
`GET /api/v1/openapi.yaml`. Un test vérifie que la spec documente exactement les
routes enregistrées : toute nouvelle route doit y être ajoutée.

### Migrations

Le schéma est décrit par les fichiers SQL numérotés de `migrations/`. L'API les applique
elle-même au démarrage, dans l'ordre, et note chaque fichier passé dans la table
`schema_migrations` : seuls les nouveaux fichiers sont joués. Chaque fichier tourne dans
une transaction, et une erreur arrête le démarrage.

Pour les lancer à la main sans démarrer l'API :

```sh
task docker:migrate   # dans le conteneur de dev
task migrate          # en local, sans Docker
```

Pour modifier le schéma, ajouter un nouveau fichier avec le numéro suivant
(`NNN_description.sql`) au lieu de modifier un fichier déjà appliqué : il ne serait pas rejoué.

À partir de la migration 032, chaque migration a un script d'annulation
`NNN_description.down.sql`, qui défait exactement ce que fait la migration. Un test fait
échouer la CI s'il manque. Pour annuler la dernière migration appliquée :

```sh
task docker:migrate:down   # dans le conteneur de dev
task migrate:down          # en local, sans Docker
```

L'annulation tourne dans une transaction et retire la migration de `schema_migrations` :
le démarrage suivant de l'API la réapplique. Les migrations 001 à 031 ne sont pas
réversibles : `migrate down` s'arrête sur elles avec une erreur, sans rien modifier.

Si la base de dev a été créée avec d'anciennes migrations et que le démarrage échoue
(par exemple `type "..." already exists`), repartir d'une base vide. Cela efface toutes
ses données :

```sh
docker compose stop db && docker compose rm -f db
docker volume rm backend_db-data
docker compose up -d db
```

### Données de démo (seeder)

Pour remplir la base de dev avec des comptes (`admin`, `moderator`, `alice`, `bob`,
`charlie` en `@traily.dev`), une photo, un parcours et des signalements à traiter
dans le dashboard :

```sh
task docker:seed
```

Le mot de passe de ces comptes est la constante `Password` de `internal/seed/seed.go`.
La commande est idempotente (on peut la relancer) et refuse de tourner si
`APP_ENV=production`.

### Référentiel d'espèces

La table `species` contient les plantes que l'app peut nommer. Sans elle, `POST /observations`
refuse toutes les espèces. Pour la remplir, une fois la stack de dev lancée :

```sh
task docker:species:import   # dans le conteneur de dev
task species:import          # en local, sans Docker
docker compose -f docker-compose.prod.yml exec api ./traily-species import   # en prod
```

La liste (800 plantes, avec leur nom français et leur classification) est embarquée dans le
binaire : l'import n'a pas besoin d'internet. On peut le relancer sans risque. Il ajoute les
plantes manquantes et met à jour les noms, la classification et les identifiants GBIF et INPN.
Une plante renommée dans la liste garde sa ligne, donc ses observations. L'import ne supprime
rien et ne touche pas aux autres colonnes (description, conseils, protection, rareté, saisons,
image).

`protection_level` vaut `none` pour toutes les plantes tant que TRA-90 n'est pas fait : cela ne
veut pas dire qu'elles ne sont pas protégées.

`task species:fetch` régénère la liste depuis GBIF et TAXREF (environ 30 secondes, internet
requis) : relire le diff de `internal/speciesref/species.csv` avant de le commiter. Pour garantir
la présence d'une plante, ajouter son nom scientifique à `internal/speciesref/include.txt`. Les
sources et leurs licences sont dans [SOURCES.md](internal/speciesref/SOURCES.md) : l'app doit
citer TAXREF.

### Signalements

- `POST /api/v1/reports` : un utilisateur connecté signale une photo, une
  observation, un parcours ou un utilisateur (`target_type`, `target_id`, `reason`).
- `GET /api/v1/moderation/reports` : liste pour le dashboard (modérateur ou admin),
  filtres `status`, `target_type`, pagination `limit`/`offset`.

### Observations (herbier et bestiaire)

Une observation, c'est une espèce vue par un randonneur, à un endroit et à un moment donnés,
avec la photo qui la prouve. Une fois la photo confirmée (`POST /api/v1/photos/{id}/confirm`),
l'app appelle `POST /api/v1/observations` avec l'identifiant de la photo, la position, et
l'espèce : soit son `species_id`, soit le `scientific_name` renvoyé par l'identification.
L'espèce peut aussi être omise si elle est inconnue. Une photo ne sert qu'à une seule
observation, et elle doit appartenir à l'utilisateur. L'espèce doit exister dans le
référentiel (`species`), rempli par [l'import](#référentiel-despèces).

`GET /api/v1/users/me/observations?category=flora` alimente l'herbier, `fauna` et `insect`
le bestiaire. Une observation non publique n'est visible que par son auteur. L'auteur peut
changer l'espèce ou la visibilité (`PATCH`), ce qui remet la validation à « en attente » si
l'espèce change, et peut la supprimer (`DELETE`) : la photo, elle, est gardée.

### Rétention et sauvegarde des photos

**Rétention.** L'API applique la politique de rétention toutes les
`PHOTO_RETENTION_INTERVAL` (1 h par défaut) :

- une photo jamais confirmée est supprimée 24 h après sa création, avec son fichier s'il a
  été envoyé ;
- un fichier qu'aucune photo ne référence plus est supprimé une fois resté 24 h sans
  modification. C'est le cas des fichiers d'un compte supprimé, dont les lignes `photos`
  partent en cascade. Ce délai protège les fichiers tout juste écrits, par exemple pendant
  une restauration ;
- une photo confirmée est gardée tant que sa ligne existe.

**Sauvegarde.** `task docker:backup` sauvegarde la base (`pg_dump`) puis le bucket dans
`backups/<date UTC>/` (`db.dump` et `objects/`, ignorés par git). On peut lui passer un
autre dossier : `task docker:backup -- /chemin/vers/dossier`. La base passe en premier : un
fichier envoyé pendant la sauvegarde n'est au pire qu'un orphelin, supprimé ensuite par la
rétention.

**Restauration.** `task docker:restore -- backups/<date UTC>` remplace la base et le bucket
par la sauvegarde : tout ce qui a été écrit depuis est perdu. La tâche demande une
confirmation. L'API est arrêtée pendant la restauration, puis relancée si elle tournait.

**Vérifier la procédure.** `task docker:backup:test` écrit un marqueur (une ligne dans une
table dédiée et un objet sous `backup-check/`), sauvegarde, efface le marqueur, restaure et
vérifie qu'il est revenu à l'identique. Elle restaure la stack de dev à son état de
quelques secondes plus tôt : à ne lancer que sur une stack de dev.

### Sans Docker

```sh
task compile
task run
```

Nécessite une instance PostgreSQL accessible avec les variables d'environnement
définies dans `.env` chargées dans le shell.

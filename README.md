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

#### Exemples OpenAPI et Microcks

Les tests du client simulent l'API avec [Microcks](https://microcks.io), à partir de
cette spec : elle est la seule source des réponses simulées, le client n'a pas ses
propres exemples. Microcks ne sert que les **exemples nommés** : un exemple de
requête et un exemple de réponse qui portent le même nom forment un échange simulé.
**Toute route ajoutée doit donc venir avec ses exemples**, sinon les tests échouent.

Pour chaque opération :

- un exemple pour le cas nominal, et un par erreur utile au client (404, 409…). Les
  noms sont en `snake_case` et décrivent le cas (`lake_loop`, `unknown_trail`) ;
- côté requête, l'exemple porte sur les paramètres (`parameters[].examples`) ou sur le
  corps (`requestBody.content.application/json.examples`) ; côté réponse, sur
  `responses.<status>.content.application/json.examples` ;
- une réponse sans corps (204) nomme ses exemples dans `x-microcks-refs`. S'il n'y a
  ni paramètre ni corps, un paramètre d'en-tête `Authorization` porte l'exemple de
  requête (voir `DELETE /users/me`) ;
- Microcks choisit l'exemple d'après le paramètre de chemin ou le paramètre de requête
  obligatoire. Sinon, l'opération doit le lui dire dans `x-microcks-operation` :
  `JSON_BODY` pour choisir d'après un champ du corps (voir `POST /auth/login`),
  `FALLBACK` pour un filtre facultatif avec un exemple par défaut (voir `GET /species`) ;
- un `$ref` dans la valeur d'un exemple n'est pas résolu : écrire la valeur en entier,
  ou référencer l'exemple entier dans `components/examples`.

Les tests de `openapi_examples_test.go` font échouer la CI si une opération n'a pas
d'exemple, si un nom de requête n'a pas de réponse, ou si Microcks ne peut pas choisir.

Les exemples utilisent les comptes du seed (mot de passe `traily-dev-password`) et ses
IDs fixes (constantes de `internal/seed/seed.go`), pour pouvoir être rejoués sur la vraie API :

| Préfixe   | Données       | Exemples                                                             |
|-----------|---------------|----------------------------------------------------------------------|
| `1000…`   | utilisateurs  | `…01` admin, `…02` moderator, `…03` alice, `…04` bob, `…05` charlie  |
| `2000…`   | traces        | `…01` Boucle du lac (seed), à bob                                    |
| `3000…`   | photos        | `…01` en attente d'envoi, `…02` envoyée, à alice                     |
| `4000…`   | espèces       | `…01` Bellis perennis, `…02` Rupicapra rupicapra                     |
| `5000…`   | signalements  | `…01` à `…04`, ceux du seed                                          |
| `6000…`   | bannissements | `…01` bob                                                            |

Un ID absent se note `00000000-0000-4000-8000-000000000000`. Les autres IDs des exemples
(dana `1000…06`, la trace `2000…02`, les photos `3000…02` et `…03`, le signalement `5000…05`,
le bannissement `6000…01`) sont ceux de lignes que l'exemple crée lui-même.
`openapi_seed_test.go` fait échouer la CI si un exemple utilise un ID qui n'est ni dans le
seed, ni dans cette liste (`createdByExamples`).

Pour voir la spec telle que Microcks la sert (Docker requis) :

```sh
task mock        # importe openapi.yaml, mock sur http://localhost:8585/rest/Traily+API/1.0.0
task mock:stop
```

Après une modification de la spec, relancer `task mock:stop && task mock`.

Pour vérifier que le mock sert chaque exemple tel qu'il est écrit (statut et corps) :

```sh
task mock && task test:mock
```

C'est le job `mock` de la CI. Il attrape ce que les tests unitaires ne voient pas : un import
refusé par Microcks, un dispatcher qui choisit le mauvais exemple, un `$ref` non résolu. La
version de Microcks est fixée à trois endroits, à changer ensemble : la tâche `mock` du
Taskfile, le service du job `mock` de `.github/workflows/ci.yml` et `microcksImage` dans
`contract_integration_test.go`.

#### Test de contrat

Le mock ne vaut que si la vraie API répond comme ses exemples. `contract_integration_test.go`
le vérifie : il seede une base, démarre l'API et Microcks, puis Microcks rejoue chaque
exemple nommé sur l'API. Chaque réponse doit avoir **le statut et le Content-Type de
l'exemple**, et un corps conforme au **schéma** du spec. Les valeurs elles-mêmes (IDs, dates)
ne sont pas comparées.

Il tourne avec les autres tests d'intégration (`task test:integration`, job `integration-test`
de la CI). Les routes authentifiées sont appelées en tant qu'alice, celles de `/moderation`
en tant que moderator, avec un vrai token.

L'ordre compte. Toutes les opérations sont rejouées d'abord, sauf celles de
`contractLaterSteps`, qui passent ensuite dans cet ordre parce qu'elles changent l'état :
bannir bob, lire son bannissement, le lever, puis supprimer le compte d'alice. Une nouvelle
route est donc testée sans toucher au test : ses exemples doivent marcher sur la base seedée.

Opérations exclues (`contractExcluded`), couvertes par les tests de parcours :

| Opération | Raison |
|---|---|
| `POST /auth/refresh` | les exemples portent des refresh tokens inventés, que la vraie API refuse |
| `POST /photos/{id}/confirm` | l'exemple `identified` demande un fichier dans le stockage et le service d'identification |

En cas d'échec, le message nomme l'opération, l'exemple et l'écart, par exemple :
`GET /trails/{id}, example "lake_loop": required property 'cover_photo_url' not found`.
Soit l'API a tort, soit l'exemple ou le schéma n'est plus à jour : corriger le bon côté.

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
`charlie` en `@traily.dev`), une photo, un parcours, deux espèces et des signalements à
traiter dans le dashboard :

```sh
task docker:seed
```

Le mot de passe de ces comptes est la constante `Password` de `internal/seed/seed.go`.
La commande est idempotente (on peut la relancer) et refuse de tourner si
`APP_ENV=production`.

Chaque ligne du seed a un ID fixe, le même que dans les exemples de `openapi.yaml` (voir
« Exemples OpenAPI et Microcks »). Une base seedée avant que ces IDs soient fixés a des IDs
aléatoires, qu'on ne peut pas réécrire (les clés étrangères ne suivent pas) : le seed
s'arrête alors avec l'erreur `database seeded before the seed IDs were fixed`. Il faut
repartir d'une base vide, comme décrit dans « Migrations », puis relancer `task docker:seed`.

### Signalements

- `POST /api/v1/reports` : un utilisateur connecté signale une photo, une
  observation, un parcours ou un utilisateur (`target_type`, `target_id`, `reason`).
- `GET /api/v1/moderation/reports` : liste pour le dashboard (modérateur ou admin),
  filtres `status`, `target_type`, pagination `limit`/`offset`.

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

# Stockage objet : nommage et organisation

Les fichiers de Traily sont rangés dans un seul bucket privé (`S3_BUCKET`), sur un stockage
compatible S3 (Garage en dev). Ce document fixe comment les objets y sont nommés.

## Convention

```
<type>/<id utilisateur>/<id objet>.<extension>
```

| Partie | Règle |
|---|---|
| `type` | Famille de fichiers, au pluriel et en minuscules. Seul `photos` existe aujourd'hui. |
| `id utilisateur` | UUID du compte propriétaire du fichier. |
| `id objet` | UUID de la ligne en base qui décrit le fichier (pour une photo, `photos.id`). |
| `extension` | Déduite du type MIME validé par l'API, jamais fournie par le client. |

Exemple : `photos/6f1c2c1e-3a53-4a52-9d6c-1d4d4f6a7b10/9590d8cc-5d40-40c1-9359-49772d616da6.jpg`.

Pour les photos, la clé est construite par `photo.StorageKey`
(`internal/domain/photo/photo.go`) et enregistrée dans `photos.storage_key`. Les
extensions possibles sont `jpg`, `png`, `webp` et `heic`.

## Règles

- **C'est le serveur qui choisit la clé.** Le client ne fournit ni nom ni chemin : il
  reçoit une URL présignée liée à une seule clé. Il ne peut donc pas écrire ailleurs dans
  le bucket, ni écraser le fichier d'un autre utilisateur, ni glisser un nom de fichier
  qui contiendrait des données personnelles ou un `../`.
- **Une clé ne change jamais.** Elle ne contient que des identifiants stables. Rattacher
  une photo à une trace ou changer sa visibilité ne la déplace pas. Une nouvelle version
  d'un fichier est un nouvel objet, avec une nouvelle clé.
- **On lit un objet par une URL présignée.** Le bucket est privé : l'API renvoie avec
  chaque photo une URL de lecture temporaire (une heure pour les photos des traces), et
  jamais l'adresse brute de l'objet.
- **La base fait référence.** Tout objet correspond à une ligne en base qui porte sa clé.
  Un objet sans ligne est orphelin et peut être supprimé.

## Pourquoi ce découpage

- **Le type en premier** isole chaque famille de fichiers. On peut ainsi appliquer à
  chacune sa propre règle de rétention, de sauvegarde ou de cache, et en ajouter une
  nouvelle (par exemple des avatars ou des tuiles de carte hors ligne) sans toucher aux
  autres.
- **L'utilisateur ensuite** regroupe tous les fichiers d'un compte sous un même préfixe.
  Supprimer un compte (droit à l'effacement) ou exporter ses données revient à traiter
  `photos/<id utilisateur>/`.
- **Pas de date, de trace ni de nom lisible** : ces informations sont en base, où elles
  peuvent changer. Les mettre dans la clé obligerait à déplacer l'objet à chaque
  modification.

## Ajouter un type de fichier

1. Choisir un préfixe au pluriel (`avatars`, `tiles`…) et le noter dans le tableau
   ci-dessus.
2. Construire la clé côté serveur à partir des identifiants en base, comme
   `photo.StorageKey`.
3. Garder la même structure `<type>/<id utilisateur>/<id objet>.<extension>`, sauf pour
   les fichiers qui n'appartiennent à aucun utilisateur. Pour ceux-là, documenter ici la
   structure retenue.

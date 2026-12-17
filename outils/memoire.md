# Mémoire de Jasette

## Mesures du 17 décembre 2026

Deux captures Linux sur la même session en cours d’exécution, avec 61 relevés
espacés d’une seconde chacune. Le bureau, le serveur et les 21 ponts Linux
étaient présents à chaque relevé. La présence d’un processus ne garantit pas
qu’un compte est connecté ou qu’il échange des messages. Les assistants IA
partagent le serveur. Le 22e pont, iMessage, nécessite macOS.

| Groupe | PSS médiane (Mio), deux captures | PSS max 1 (Mio) | PSS max 2 (Mio) | RSS médiane (Mio), deux captures |
|---|---:|---:|---:|---:|
| Bureau | 465,5 | 465,5 | 465,5 | 535,0 |
| Serveur | 22,0 | 22,6 | 22,0 | 23,8 |
| 21 ponts | 259,1 | 259,1 | 275,3 | 295,8 |
| Ensemble | 746,6 | 747,2 | 762,9 | 854,6 |

Le bureau représente environ 62 % de la PSS médiane totale. Les trois ponts les
plus lourds en médiane sont Instagram (33,0 Mio), Meta (25,9 Mio) et Signal
(23,2 Mio). Dans la seconde capture, Zulip atteint ponctuellement 22,8 Mio
contre une médiane de 6,5 Mio. Ces relevés sans charge imposée servent de
référence. Ils ne mesurent ni l’effet du nouveau cache ni la consommation lors
d’une synchronisation simultanée de tous les comptes.

## Reproduire sous Linux

Avec Jasette déjà lancé et Python 3.9 ou supérieur, depuis la racine du dépôt,
choisir un fichier de sortie inexistant.

```sh
python3 outils/memoire.py -n 61 --sortie .cache/memoire.jsonl
python3 outils/memoire.py --lire .cache/memoire.jsonl
```

L’outil lit les compteurs de `/proc/<pid>/smaps_rollup` des exécutables Jasette
visibles de l’utilisateur courant. Il regroupe les instances de même nom et
conserve uniquement les noms et les compteurs en Kio. Vérifier la colonne
« Présent » pour repérer les processus absents de certains relevés. La médiane
par programme porte sur ses seuls relevés présents. Les totaux sont calculés à
chaque instant avant agrégation.

La PSS répartit la mémoire résidente partagée entre processus, tandis que la
somme des RSS compte plusieurs fois les pages communes. Le swap proportionnel
est indiqué à part. La mémoire vidéo dédiée échappe à cette mesure.

## Complément sur macOS

Avec les 22 ponts démarrés, cette commande propose un relevé instantané de RSS
en Mio. Vérifier la présence de `jasette-imessage` et des autres ponts dans la
liste. Cette commande reste à valider sur Mac. Garder cette mesure séparée de
la PSS Linux.

```sh
ps -U "$(id -un)" -o rss=,comm= | awk '
  {
    rss = $1
    sub(/^[[:space:]]*[0-9]+[[:space:]]+/, "")
    sub(/^.*\//, "")
    if ($0 ~ /^jasette(-[a-z]+)?$/) {
      printf "%-22s %.1f Mio\n", $0, rss/1024
      total += rss
    }
  }
  END { printf "Total RSS %.1f Mio\n", total/1024 }'
```

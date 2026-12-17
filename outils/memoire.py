#!/usr/bin/env python3
"""Mesure mémoire Linux des processus Jasette de l’utilisateur courant."""

import argparse
import json
import os
from pathlib import Path
from statistics import median
import time


PONTS = {"jasette-" + nom for nom in """
bluesky discord groupme ig imessage irc linkedin mastodon matrix meta pont
reddit signal slack snapchat telegram threads tiktok wa x xmpp zulip
""".split()}
PROGRAMMES = PONTS | {"jasette", "jasette-serveur"}
CHAMPS = ("Rss", "Pss", "SwapPss")


def mesurer():
    resultat = {}
    for proc in Path("/proc").glob("[0-9]*"):
        try:
            if proc.stat().st_uid != os.getuid():
                continue
            nom = Path(os.readlink(proc / "exe")).name.removesuffix(" (deleted)")
        except (PermissionError, FileNotFoundError, ProcessLookupError):
            continue
        try:
            if nom not in PROGRAMMES:
                continue
            lignes = (proc / "smaps_rollup").read_text().splitlines()
        except (FileNotFoundError, ProcessLookupError):
            continue
        valeurs = {}
        for ligne in lignes:
            champ, _, valeur = ligne.partition(":")
            if champ in CHAMPS:
                valeurs[champ] = int(valeur.split()[0])
        total = resultat.setdefault(nom, dict.fromkeys(CHAMPS, 0))
        for champ in CHAMPS:
            total[champ] += valeurs[champ]
    return resultat


def resume(mesures):
    noms = set().union(*mesures)
    if not noms:
        raise SystemExit("Aucun processus Jasette mesurable.")
    print(f"{len(mesures)} échantillons, {len(noms & PONTS)} ponts distincts. Valeurs en Mio.")
    print(f"{'Programme':20} {'Présent':>8} {'PSS méd.':>10} {'PSS max':>10} {'RSS méd.':>10} {'Swap méd.':>10}")

    def afficher(nom, groupe):
        series = [[sum(m[n][c] for n in groupe.intersection(m)) / 1024 for c in CHAMPS]
                  for m in mesures if groupe.intersection(m)]
        if series:
            rss, pss, swap = zip(*series)
            print(f"{nom:20} {len(series):8} {median(pss):10.1f} {max(pss):10.1f} "
                  f"{median(rss):10.1f} {median(swap):10.1f}")

    for nom in sorted(noms):
        afficher(nom, {nom})
    afficher("Ponts", PONTS)
    afficher("Total", noms)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("-n", type=int, default=61, help="Nombre de mesures espacées d’une seconde")
    parser.add_argument("--lire", type=Path, help="Résumer une capture JSONL existante")
    parser.add_argument("--sortie", type=Path, help="Conserver les mesures brutes en JSONL")
    args = parser.parse_args()
    if args.lire:
        with args.lire.open() as fichier:
            resume([json.loads(ligne) for ligne in fichier])
        return
    if args.n < 1:
        parser.error("Il faut au moins une mesure.")
    mesures = []
    debut = time.monotonic()
    for i in range(args.n):
        time.sleep(max(0, debut + i - time.monotonic()))
        mesures.append(mesurer())
    if args.sortie:
        with args.sortie.open("x") as fichier:
            for m in mesures:
                print(json.dumps(m), file=fichier)
    resume(mesures)


if __name__ == "__main__":
    main()

# Synchronisation

Chaque scénario de [synchronisation.json](synchronisation.json) utilise le format
de message des ponts. Les trois clients fusionnent la liste `avant` avec les
messages `recus` deux fois indépendamment. Les champs `page` (réponse du pont)
et `copie` (cache du serveur) donnent les identifiants attendus, dans l’ordre.

Le champ facultatif `mobile` précise les attentes propres à Android et iOS.
Ces interfaces placent les envois en attente en bas et conservent les messages
plus anciens quand une nouvelle page ne recoupe pas la précédente. Le bureau
classe les envois par heure et écarte l’ancien historique disjoint.

Depuis la racine du dépôt, lancer les tests avec les commandes suivantes.

```sh
cargo test --locked --bin jasette cache::synchronisation
(cd android && ./gradlew :app:testPlayDebugUnitTest --tests ca.jasette.android.SynchronisationTest)
bash ios/essai/synchronisation.sh
```

Le test Swift compile les modèles de production et leur décodeur avec Swift 6
sur Linux ou macOS. Il utilise une traduction neutre et ne lance aucune interface.

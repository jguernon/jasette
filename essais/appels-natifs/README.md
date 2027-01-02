# Essais locaux des appels Telegram et Signal

Ces essais fonctionnent dans une copie isolée de Jasette sur Linux x86-64. Ils créent deux correspondants de test sans compte et utilisent des sons et des images synthétiques. Les appareils sonores de Signal sont privés et virtuels. Les relais externes restent désactivés.

Chaque message de signalisation du moteur passe par le format du pont, puis par le gestionnaire d’événements du serveur Jasette avec trois clients simulés. Le test échoue si un autre appareil reçoit le message destiné au client choisi.

- Telegram utilise NTgCalls, des paramètres de laboratoire et les types TL de gotd pour les messages de signalisation. Les deux moteurs doivent recevoir des échantillons sonores et, pour la vidéo, des images décodées.
- Signal utilise deux processus RingRTC et les messages protobuf de la version de signalmeow du projet. Chaque processus doit recevoir la fréquence sonore de l’autre. Le test vidéo vérifie le décodage dans les deux sens.

## Limites

Aucun compte, serveur distant, contact ou périphérique physique ne participe au test. Les identités, le choix de l’appareil, le décrochage et les IP locales sont propres au laboratoire. Le test exerce le routage des événements vers un appareil déjà choisi. Il ne vérifie ni la commande d’appel depuis l’interface de Jasette, ni le transport authentifié des services, ni la traversée des réseaux mobiles. Le mode --window exerce les fenêtres Qt et leurs moteurs. Les paquets sans moteur local conservent les avis d’appel. Les comptes de production ne participent pas aux essais.

## Reproduction

Depuis la racine de la copie, avec les outils de compilation Jasette, Python 3.14, Node.js 22, les utilitaires PulseAudio et les bibliothèques de compilation de Signal déjà préparées par le projet. Définir CACHE_JASETTE comme le chemin absolu du dossier de cache du projet existant.

```bash
export GOEXPERIMENT=jsonv2
export GOMODCACHE="$CACHE_JASETTE/gomod" GOCACHE="$CACHE_JASETTE/gocache" GOPATH="$CACHE_JASETTE/gopath"
mkdir -p .cache/pulse .cache/ring
python3 -m venv .cache/venv
.cache/venv/bin/pip install --only-binary=:all: ntgcalls==3.0.7
npm install --prefix .cache/ring --ignore-scripts --no-audit --no-fund @signalapp/ringrtc@2.79.0
(cd .cache/ring && npm rebuild @signalapp/ringrtc)
(cd .cache/pulse && apt download pulseaudio && dpkg-deb -x pulseaudio*.deb .)
go -C serveur test -c -o "$PWD/.cache/serveur.test" .
go -C pont-telegram test -c -o "$PWD/.cache/pont-telegram.test" .
CGO_ENABLED=1 LIBRARY_PATH="$CACHE_JASETTE/libsignal-target/release" CGO_LDFLAGS="'-L$CACHE_JASETTE/staticlibs'" \
  go -C pont-signal test -c -o "$PWD/.cache/pont-signal.test" .
essais/appels-natifs/tester.sh 3
```

La préparation télécharge les dépendances. Les exécutables de test communiquent ensuite par des tubes locaux. La commande finale répète trois fois les scénarios audio et vidéo pour chaque service.

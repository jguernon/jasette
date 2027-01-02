"""Two Jasette call windows offscreen with synthetic microphone/camera, no real account."""
import json
import os
from pathlib import Path
import select
import subprocess
import sys

os.environ.update(QT_QPA_PLATFORM="offscreen", QT_QUICK_BACKEND="software",
                  QTWEBENGINE_CHROMIUM_FLAGS="--use-fake-device-for-media-stream --disable-gpu --mute-audio")
src = Path("connexion/jasette-appel.py").read_text()
html = Path("assets/appels/appel.html").read_text()


def send(p, **data):
    p.stdin.write(json.dumps(data) + '\n')
    p.stdin.flush()


def read(p, action):
    if not select.select([p.stdout], [], [], 18)[0]:
        raise TimeoutError(action)
    line = p.stdout.readline()
    assert line, ('process stopped', p.poll())
    d = json.loads(line)
    assert d["action"] == action, (action, d["action"])
    print(action, flush=True)
    return d


# Verify actual inbound media rather than just SDP and a connection state.
stats = """
let checked=false;
const statsTimer=setInterval(async()=>{
    if(checked || phase!=="active")return;
    const inbound=new Set();
    (await pc.getStats()).forEach(r=>{
        if(r.type==="inbound-rtp" && r.packetsReceived>0 && (r.kind!=="video" || r.framesDecoded>0))inbound.add(r.kind);
    });
    if(inbound.has("audio") && (!video || inbound.has("video"))){
        const showing=player=>!player.hidden && getComputedStyle(player).opacity==="1";
        if(video){
            if(!showing(el("remote")) || !showing(el("local")) || !document.body.classList.contains("playing"))return;
        }else if(!el("remote").hidden || !el("local").hidden || el("remote").srcObject ||
                 !el("voice").srcObject || el("voice").paused || document.body.classList.contains("playing"))return;
        checked=true;
        clearInterval(statsTimer);
        post("media");
    }
},250);
"""
html = html.replace("</script>", stats + "</script>")


def exchange(sdp, role):
    def jasette(mode, data):
        result = subprocess.run([".cache/testxmpp", "-test.run=^TestJingleMedia$"],
                                input=data, text=True, capture_output=True, timeout=10, check=True,
                                env=dict(os.environ, JASETTE_JINGLE_TEST="1",
                                         JASETTE_JINGLE_DIRECTION=mode, JASETTE_JINGLE_ROLE=role))
        return json.loads(result.stdout.splitlines()[0])

    def stanza(mode, data):
        result = subprocess.run(["node", "essais/jingle-stanza.cjs", mode, role],
                                input=data, text=True, capture_output=True, timeout=10, check=True)
        return result.stdout.replace("\n", "\r\n") if mode == "decode" else result.stdout

    if "--stanza" in sys.argv:
        sender, receiver = (jasette, stanza) if role == "initiator" else (stanza, jasette)
        if "--reverse" in sys.argv:
            sender, receiver = receiver, sender
        return receiver("decode", sender("encode", sdp))
    return jasette("loop", sdp) if "--jingle" in sys.argv else sdp


def new(incoming, video):
    p = subprocess.Popen([sys.executable, '-c', src, src], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    send(p, init=dict(action='init', video=video, incoming=incoming, name='Jasette'),
         html=html.replace('ring();', 'ring();setTimeout(accept,10);'), video=video)
    return p


for video in [False, True]:
    a, b = new(False, video), new(True, video)
    try:
        read(a, 'start')
        read(b, 'accept')
        send(a, action='prepare', video=video)
        offer = read(a, 'sdp')['sdp']
        assert ('m=video ' in offer) == video and 'm=audio ' in offer
        send(b, action='prepare', video=video, offer=exchange(offer, "initiator"))
        answer = read(b, 'sdp')['sdp']
        send(a, action='answer', sdp=exchange(answer, "responder"))
        read(a, 'alive')
        read(b, 'alive')
        read(a, 'media')
        read(b, 'media')
        for p in [a, b]:
            send(p, action='end')
        for p in [a, b]:
            assert p.wait(timeout=7) == 0
        print('Connected and closed, video:', video)
    finally:
        for p in [a, b]:
            if p.poll() is None:
                p.kill()

# A native-only invite can be dismissed locally. No command affecting
# another device and no start of media capture should leave the window.
for service in ["Telegram", "Signal"]:
    p = subprocess.Popen([sys.executable, '-c', src, src], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    try:
        send(p, init=dict(action='init', video=False, incoming=True, name='Test',
                          noticeService=service, remaining=350), html=html, video=False)
        assert p.wait(timeout=8) == 0
        assert not p.stdout.read().strip()
        print("Notice closed locally:", service)
    finally:
        if p.poll() is None:
            p.kill()

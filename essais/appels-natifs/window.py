"""Two real Qt call windows using virtual devices, local signalling, no accounts."""
import base64
import json
import os
from pathlib import Path
import queue
import subprocess
import sys
import threading
import time
import uuid

tmp = Path(os.environ['RTC_FIXTURE'])
assert tmp.parent == Path('/tmp') and tmp.name.startswith('jasette-rtc-')
service = 'telegram' if '--telegram' in sys.argv else 'signal'
video = '--video' in sys.argv
root = Path('.cache/bin/appels').resolve()
if service == 'signal':
    # No external TURN in this fixture. The installed worker stays relay-only.
    stage = tmp/'appels'
    stage.mkdir()
    for n in ('node','node_modules'):
        (stage/n).symlink_to(root/n)
    (stage/'signal.cjs').write_text((root/'signal.cjs').read_text().replace('hideIp:true','hideIp:false'))
    root = stage
qt = Path.home()/'.local/lib/jasette/qt-dots/usr/lib'
src = Path('connexion/jasette-appel.py').read_text()
src = src.replace('        if action == "close":', '''
        if action == "snapshot":
            if os.getenv("RTC_CAPTURE"):
                assert view.grab().save(str(Path(os.environ["RTC_CAPTURE"])/msg["file"]))
            continue
        if action == "close":''')
html = Path('assets/appels/appel.html').read_text().replace('ring();','ring();setTimeout(()=>el("accept").click(),120);')
html = html.replace('</script>', """
const test=setInterval(()=>{
    if(phase!=="active"||el("mic").hidden)return;
    if(video&&(el("nativeView").hidden||el("cam").hidden||el("local").readyState<2))return;
    clearInterval(test);
    const snap=file=>post("snapshot",{file});
    const click=id=>el(id).click();
    setTimeout(()=>snap(video?"10-video.png":"08-audio.png"),1200);
    setTimeout(()=>click("mic"),1500);
    setTimeout(()=>snap(video?"11-video-sourdine.png":"09-audio-sourdine.png"),1850);
    if(video){
        setTimeout(()=>click("cam"),2100);
        setTimeout(()=>snap("13-tout-coupe.png"),2450);
    }
    setTimeout(()=>click("mic"),2700);
    if(video){
        setTimeout(()=>snap("12-camera-coupee.png"),3100);
        setTimeout(()=>click("cam"),3400);
    }
    setTimeout(()=>{
        if(el("mic").getAttribute("aria-pressed")==="false" && (!video || media.getVideoTracks()[0].enabled))
            post("validated");
    },4400);
},100);
</script>""")
peers = []
events = queue.Queue()
def listen(p,i):
    for line in p.stdout:
        events.put((i,json.loads(line)))
    events.put((i,dict(action='stopped')))

def send(i,**data):
    peers[i].stdin.write(json.dumps(data)+'\n')
    peers[i].stdin.flush()

def through(binary, test, value):
    result = subprocess.run(['.cache/'+binary+'.test', '-test.run=^TestNative'+test+'$'],
                            input=json.dumps(value)+'\n', text=True, timeout=4, capture_output=True,
                            check=True, env=dict(os.environ,JASETTE_TEST_BRIDGE=service))
    return json.loads(result.stdout.splitlines()[0])

def forward(i,op,body):
    if op=='signal':
        if service=='signal':
            body['message']=through('pont-signal','SignalCodec',body['message'])
        else:
            body=through('pont-telegram','TelegramCodec',body)
    data=dict(op=op,body=body)
    routed=through('serveur','CallRouter',dict(to=i,data=data))
    assert routed==data
    send(i,action='native',native_data=routed)

def encode(b):
    return base64.b64encode(b).decode()

def setup():
    if service=='telegram':
        prime=subprocess.check_output(['node','-e',"process.stdout.write(require('node:crypto').getDiffieHellman('modp14').getPrime())"])
        return [dict(g=2,p=encode(prime),random=encode(os.urandom(256)),hash=None,incoming=bool(i),video=video) for i in range(2)]
    ids=[str(uuid.uuid4()) for _ in range(2)]
    pubs=[encode(os.urandom(32)) for _ in ids]
    return [dict(local=ids[i],remote=ids[1-i],sender=pubs[1-i],receiver=pubs[i],
                 device=i+1,ice=[],incoming=bool(i),video=video) for i in range(2)]

try:
    for i in range(2):
        d=tmp/str(i)
        assert (d/'pulse').is_socket()
        env=dict(os.environ,HOME=str(d),XDG_RUNTIME_DIR=str(d),PULSE_SERVER='unix:'+str(d/'pulse'),
                 PULSE_SOURCE='microphone',PULSE_SINK='output',ALSA_CONFIG_PATH='/dev/null',
                 DBUS_SESSION_BUS_ADDRESS='unix:path='+str(d/'no-bus'),
                 QT_QPA_PLATFORM='offscreen',QT_QUICK_BACKEND='software',
                 QTWEBENGINE_CHROMIUM_FLAGS='--use-fake-device-for-media-stream --disable-gpu --mute-audio')
        if qt.exists():
            env.update(PYTHONPATH=str(qt/'python3/dist-packages'),LD_LIBRARY_PATH=str(qt/'x86_64-linux-gnu'))
        if i: env.pop('RTC_CAPTURE',None)
        p=subprocess.Popen([sys.executable,'-c',src,src],stdin=subprocess.PIPE,stdout=subprocess.PIPE,text=True,env=env)
        peers.append(p)
        threading.Thread(target=listen,args=(p,i),daemon=True).start()
        send(i,init=dict(action='init',name='Camille Martin',video=video,incoming=bool(i),nativeService=service),
             html=html,video=video,native_root=str(root))
    bodies=setup()
    ready,alive,done=set(),set(),set()
    deadline=time.monotonic()+19
    while len(done)<2:
        i,m=events.get(timeout=max(.01,deadline-time.monotonic()))
        act=m['action']
        if act!='native':print(i,act,flush=True)
        if act==('accept' if i else 'start'):
            ready.add(i)
            if len(ready)==2:
                if service=='signal':forward(1,'init',bodies[1])
                forward(0,'init',bodies[0])
        elif act=='alive':alive.add(i)
        elif act=='validated':done.add(i)
        elif act=='native':
            d=m['native_data']
            op=d['op']
            if service=='signal':
                assert op=='signal'
                forward(1-i,op,dict(message=d['message'],source=i+1,age=0))
            elif op=='init' and i==0:
                versions=d['versions']
                forward(1,'init',dict(bodies[1],hash=d['data']))
            elif op=='init' and i==1:forward(0,'exchange',dict(gb=d['data']))
            elif op=='confirm':
                for j in range(2):
                    forward(j,'connect',dict(ga=d['data'],fingerprint=d['fingerprint'],versions=versions,
                                             servers=[],p2p=True,params=''))
            elif op=='signal':forward(1-i,op,d['data'])
            else:raise AssertionError(op)
        else:raise AssertionError(act)
    assert len(alive)==2
    for i in range(2):send(i,action='end')
    for p in peers:assert p.wait(timeout=4)==0
    print('Qt windows OK',service,'video',video)
finally:
    for p in peers:
        if p.poll() is None:
            p.kill()
            p.wait()

"""Run RingRTC on private, virtual-only sound servers with no hardware modules."""
import contextlib
import math
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
from array import array

base = Path(".cache/pulse/usr").resolve()
modules = next((base/'lib').glob("pulse-*/modules"))
audio = base/'bin/pulseaudio'
library = base/'lib/x86_64-linux-gnu/pulseaudio'
frequencies = [440, 760]
with tempfile.TemporaryDirectory(prefix='jasette-rtc-',dir='/tmp') as temp, contextlib.ExitStack() as stack:
    outputs=[]
    def spawn(argv, env, **kwargs):
        child=subprocess.Popen(argv,env=env,**kwargs)
        def cleanup():
            if child.poll() is None:
                child.terminate()
                try: child.wait(timeout=2)
                except subprocess.TimeoutExpired:
                    child.kill()
                    child.wait()
        stack.callback(cleanup)
        return child
    for i in range(2):
        d=Path(temp)/str(i)
        d.mkdir(mode=0o700)
        env=dict(os.environ,HOME=str(d),XDG_RUNTIME_DIR=str(d),PULSE_RUNTIME_PATH=str(d),
                 PULSE_STATE_PATH=str(d),DBUS_SESSION_BUS_ADDRESS='unix:path='+str(d/'no-bus'),LD_LIBRARY_PATH=str(library)+':'+str(modules))
        server=spawn([audio,'-n','--daemonize=no','--exit-idle-time=-1','--disable-shm=yes',
                      '--log-level=error','--dl-search-path='+str(modules),
                      '-L','module-null-sink sink_name=feed rate=48000',
                      '-L','module-remap-source source_name=microphone master=feed.monitor',
                      '-L','module-null-sink sink_name=output rate=48000',
                      '-L','module-native-protocol-unix socket='+str(d/'pulse')],
                     env)
        env['PULSE_SERVER']='unix:'+str(d/'pulse')
        for _ in range(60):
            if (d/'pulse').exists(): break
            assert server.poll() is None, 'Virtual audio server stopped'
            time.sleep(.05)
        assert (d/'pulse').exists()
        for kind, name in [('sink','output'),('source','microphone')]:
            subprocess.run(['pactl','set-default-'+kind,name],env=env,check=True)
        source=d/'synthetic.pcm'
        tone = array('h', [int(8300*math.sin(2*math.pi*frequencies[i]*k/48000))
                           for k in range(4800)]).tobytes()
        source.write_bytes(tone*260)
        fmt=['--raw','--format=s16le','--rate=48000','--channels=1','--latency-msec=40']
        spawn(['pacat','--playback','--device=feed',*fmt,str(source)],env)
        out=d/'remote.pcm'
        spawn(['pacat','--record','--device=output.monitor',*fmt,str(out)],env)
        outputs.append(out)
    cmd = ([sys.executable,'essais/appels-natifs/window.py'] if '--window' in sys.argv else ['node','essais/appels-natifs/signal.cjs'])
    subprocess.run([*cmd,*sys.argv[1:]],
                   env=dict(os.environ,RTC_FIXTURE=temp),timeout=26,check=True)
    for i,p in enumerate(outputs):
        samples = array('h',p.read_bytes())
        assert max(samples,default=0)>100,'Remote audio not detected'
        # Check sustained output across many 100ms windows. A single loud
        # transient (e.g. when unmuting) is not proof of received media.
        def strength(block, freq):
            return sum(sum(x * wave(2*math.pi*freq*k/48000)
                           for k,x in enumerate(block))**2 for wave in (math.cos,math.sin))
        remote,local=0,0
        for k in range(0,len(samples)-4800,4800):
            block=samples[k:k+4800]
            if max(block)<100:
                continue
            a,b=strength(block,frequencies[1-i]),strength(block,frequencies[i])
            remote+=a>4*b and a>1e10
            local+=b>4*a and b>1e10
        print('Tone windows',i,'remote',remote,'local',local)
        assert remote>=3 and remote>4*local,'Missing peer tone or unexpected loopback'
        print('Received peer',i,'remote tone',frequencies[1-i],'Hz')

"""One NTgCalls endpoint. The bridge owns the Telegram account and RPCs."""
import asyncio
import base64
import json
import sys
import time

import ntgcalls as n
from PIL import Image

encode = lambda data: base64.b64encode(data).decode('ascii')
decode = lambda text: base64.b64decode(text,validate=True)


def post(action, **kw):
    print(json.dumps(dict(action=action, **kw),separators=(',',':')),flush=True)


def signal(op, **kw):
    post('native',native_data=dict(op=op,**kw))


class Endpoint:
    # The worker has exactly one call and receives no account tokens.
    uid = 1
    incoming = False
    muted = False
    video = False
    camera = True
    connected = False
    configured = False

    def __init__(self):
        self.loop = asyncio.get_running_loop()
        self.rtc = n.NTgCalls()
        self.audio = asyncio.Queue(maxsize=25)
        self.commands = asyncio.Queue(maxsize=64)
        self.early = []
        self.readers = []
        self.processes = []
        self.last_frame = 0
        self.rtc.on_signaling_data(lambda _, data: self.loop.call_soon_threadsafe(
            self.commands.put_nowait, ('send', data)))
        self.rtc.on_connection_change(lambda _, info: self.loop.call_soon_threadsafe(
            self.commands.put_nowait, ('state', info.state)))
        self.rtc.on_frames(self.frames)

    def frames(self, _, mode, device, frames):
        if mode != n.PLAYBACK or not self.connected:
            return
        for frame in frames:
            if device == n.MICROPHONE:
                self.loop.call_soon_threadsafe(self.output_audio,frame.data)
            elif device == n.CAMERA and time.monotonic()-self.last_frame > .065:
                self.last_frame = time.monotonic()
                self.loop.call_soon_threadsafe(self.draw,frame.data,frame.frame_data.width,frame.frame_data.height)

    def output_audio(self,data):
        if self.audio.full():
            self.audio.get_nowait()
        self.audio.put_nowait(data)

    def draw(self,raw,w,h):
        if w<=0 or h<=0 or w*h>4096*2160 or len(raw)<w*h*3//2:
            return
        y=w*h
        planes=[Image.frombytes('L',(w,h),raw[:y])]
        for i in (y,y+y//4):
            planes.append(Image.frombytes('L',(w//2,h//2),raw[i:i+y//4]).resize((w,h)))
        image=Image.merge('YCbCr',planes).convert('RGBA')
        image.thumbnail((640,480))
        post('pixels',w=image.width,h=image.height,pixels=encode(image.tobytes()))

    async def microphone(self,proc):
        while True:
            data=await proc.stdout.readexactly(960)
            await self.rtc.send_external_frame(self.uid,n.MICROPHONE,bytes(960) if self.muted else data,n.FrameData())

    async def speaker(self,proc):
        while True:
            proc.stdin.write(await self.audio.get())
            await proc.stdin.drain()

    async def start_audio(self):
        for mode,run in (('--record',self.microphone),('--playback',self.speaker)):
            proc=await asyncio.create_subprocess_exec('pacat',mode,'--raw','--format=s16le',
                '--rate=48000','--channels=1','--latency-msec=50','--client-name=Jasette',
                stdin=asyncio.subprocess.PIPE,stdout=asyncio.subprocess.PIPE,
                stderr=asyncio.subprocess.DEVNULL)
            self.processes.append(proc)
            task=asyncio.create_task(run(proc))
            task.add_done_callback(lambda t:self.commands.put_nowait(('close',None)))
            self.readers.append(task)

    async def init(self,b):
        self.incoming,self.video=b['incoming'],b['video']
        await self.rtc.create_p2p_call(self.uid)
        a=n.AudioDescription(n.EXTERNAL,48000,1,'',True)
        v=n.VideoDescription(n.EXTERNAL,320,240,15,'',True) if self.video else None
        for mode in [n.CAPTURE,n.PLAYBACK]:
            await self.rtc.set_stream_sources(self.uid,mode,n.MediaDescription(a,None,v,None))
        cfg=n.DhConfig(b['g'],decode(b['p']),decode(b['random']))
        data=await self.rtc.init_exchange(self.uid,cfg,decode(b['hash']) if self.incoming else None)
        protocol=n.NTgCalls.get_protocol()
        signal('init',data=encode(data),min=protocol.min_layer,max=protocol.max_layer,
               versions=protocol.library_versions,p2p=protocol.udp_p2p,reflector=protocol.udp_reflector)

    async def connect(self,b):
        if self.incoming:
            await self.rtc.exchange_keys(self.uid,decode(b['ga']),int(b['fingerprint']))
        servers=[n.RTCServer(int(s['id']),s['ip'],s['ipv6'],s['port'],s.get('username'),
                 s.get('password'),s.get('turn',False),s.get('stun',False),s.get('tcp',False),
                 decode(s['tag']) if s.get('tag') else None) for s in b['servers']]
        await self.rtc.connect_p2p(self.uid,servers,b['versions'],b['p2p'],b['params'] or None)
        self.configured=True
        for packet in self.early:
            await self.rtc.send_signaling_data(self.uid,packet)
        self.early.clear()

    async def read(self):
        reader=asyncio.StreamReader(limit=512*1024)
        await self.loop.connect_read_pipe(lambda:asyncio.StreamReaderProtocol(reader),sys.stdin)
        try:
            while line:=await reader.readline():
                v=json.loads(line)
                await self.commands.put((v['op'],v.get('body')))
        finally:
            await self.commands.put(('close',None))

    async def run(self):
        self.readers.append(asyncio.create_task(self.read()))
        try:
            while True:
                op,b=await self.commands.get()
                if op=='close':break
                if op=='init':await self.init(b)
                elif op=='exchange':
                    params=await self.rtc.exchange_keys(self.uid,decode(b['gb']),0)
                    signal('confirm',data=encode(params.g_a_or_b),fingerprint=str(params.key_fingerprint))
                elif op=='connect':await self.connect(b)
                elif op=='state':
                    if b in (n.FAILED,n.CLOSED):break
                    if b==n.CONNECTED and not self.connected:
                        self.connected=True
                        await self.start_audio()
                        post('connected')
                elif op=='send':signal('signal',data=encode(b))
                elif op=='signal':
                    if self.configured:await self.rtc.send_signaling_data(self.uid,decode(b))
                    elif len(self.early)<64:self.early.append(decode(b))
                elif op=='mute':self.muted=b
                elif op=='camera':self.camera=b
                elif op=='pixels' and self.connected and self.video and self.camera:
                    img=Image.frombytes('RGBA',(320,240),decode(b)).convert('YCbCr')
                    y,u,v=img.split()
                    raw=y.tobytes()+u.resize((160,120)).tobytes()+v.resize((160,120)).tobytes()
                    meta=n.FrameData(int(time.time()*1000),n.VideoRotation.VIDEO_ROTATION_0,320,240)
                    await self.rtc.send_external_frame(self.uid,n.CAMERA,raw,meta)
        finally:
            self.connected=False
            for t in self.readers:t.cancel()
            for proc in self.processes:
                if proc.returncode is None:proc.terminate()
            await asyncio.gather(*(p.wait() for p in self.processes),return_exceptions=True)
            await asyncio.gather(self.rtc.stop(self.uid),return_exceptions=True)


async def main():
    try:
        await Endpoint().run()
    finally:
        post('closed')


if __name__=='__main__':
    asyncio.run(main())

"""Two isolated NTgCalls participants with synthetic audio/video. No accounts."""
import asyncio
import base64
import json
import math
import os
import subprocess
import sys
import time
from array import array
from collections import Counter

os.environ.update(PULSE_SERVER='unix:/nonexistent/jasette-test', ALSA_CONFIG_PATH='/dev/null')
import ntgcalls as n


def roundtrip(to, payload):
    # Real Telegram TL types and production Jasette event routing, isolated
    # from both the live Telegram service and the installed Jasette server.
    data = base64.b64encode(payload).decode()
    for binary, test in [('pont-telegram','TelegramCodec'), ('serveur','CallRouter')]:
        obj = dict(to=to, data=data) if binary == 'serveur' else data
        result = subprocess.run(['.cache/'+binary+'.test', '-test.run=^TestNative'+test+'$'],
                                input=json.dumps(obj)+'\n', text=True, timeout=5,
                                env=dict(os.environ,JASETTE_TEST_BRIDGE='telegram'),
                                capture_output=True,check=True)
        data = json.loads(result.stdout.splitlines()[0])
    decoded = base64.b64decode(data,validate=True)
    assert decoded == payload
    return decoded


class Peer:
    def __init__(self, uid, video):
        self.uid = uid
        self.video = video
        self.rtc = n.NTgCalls()
        self.ready = asyncio.Event()
        self.received = Counter()
        self.signals = asyncio.Queue()
        loop = asyncio.get_running_loop()

        def state(_, info):
            if info.state == n.CONNECTED:
                loop.call_soon_threadsafe(self.ready.set)
            print(f'{self.uid} {info.state}', flush=True)

        def receive(_, mode, device, frames):
            if mode != n.PLAYBACK:
                return
            for frame in frames:
                if device == n.MICROPHONE and len(frame.data) and max(array('h', frame.data)) > 100:
                    self.received['audio'] += 1
                if device == n.CAMERA and len(frame.data) >= 160 * 120 and any(frame.data[:256]):
                    self.received['video'] += 1

        self.rtc.on_connection_change(state)
        self.rtc.on_frames(receive)
        self.rtc.on_signaling_data(lambda _, data: loop.call_soon_threadsafe(self.signals.put_nowait, data))

    async def prepare(self):
        await self.rtc.create_p2p_call(self.uid)
        audio = n.AudioDescription(n.EXTERNAL, 48000, 1, '', True)
        video = n.VideoDescription(n.EXTERNAL, 320, 240, 15, '', True) if self.video else None
        await self.rtc.set_stream_sources(self.uid, n.CAPTURE, n.MediaDescription(audio, None, video, None))
        await self.rtc.set_stream_sources(self.uid, n.PLAYBACK, n.MediaDescription(audio, None, video, None))

    async def forward(self, other):
        while True:
            data = await self.signals.get()
            frame = await asyncio.to_thread(roundtrip,other.uid-1,data)
            await other.rtc.send_signaling_data(other.uid, frame)
            self.received["routed"] += 1

    async def stream(self):
        tone = array('h', [int(8000*math.sin(2*math.pi*(400+self.uid*100)*i/48000))
                           for i in range(480)]).tobytes()
        start = time.monotonic()
        for i in range(500):
            await self.rtc.send_external_frame(self.uid, n.MICROPHONE, tone, n.FrameData())
            if self.video and i % 7 == 0:
                image = bytes([60+i%140])*(320*240)+bytes([128])*(320*240//2)
                frame = n.FrameData(int(time.time()*1000), n.VideoRotation.VIDEO_ROTATION_0, 320, 240)
                await self.rtc.send_external_frame(self.uid, n.CAMERA, image, frame)
            await asyncio.sleep(max(0, start + (i+1)/100-time.monotonic()))


async def test(video):
    a,b = Peer(1,video), Peer(2,video)
    peers = [a,b]
    tasks = []
    try:
        for p in peers:
            await p.prepare()
        # Standard public group for the local fixture. NTgCalls performs the complete
        # negotiation. Production parameters would come from Telegram.
        group = subprocess.check_output(['node', '-e', "process.stdout.write(require('node:crypto').getDiffieHellman('modp14').getPrime())"])
        def config():
            return n.DhConfig(2, group, os.urandom(256))
        request = await a.rtc.init_exchange(a.uid, config(), None)
        answer = await b.rtc.init_exchange(b.uid, config(), request)
        conf = await a.rtc.exchange_keys(a.uid, answer, 0)
        await b.rtc.exchange_keys(b.uid, conf.g_a_or_b, conf.key_fingerprint)
        print('NTgCalls negotiation OK',flush=True)
        for p in peers:
            await p.rtc.connect_p2p(p.uid, [], n.NTgCalls.get_protocol().library_versions, True, None)
        tasks = [asyncio.create_task(a.forward(b)),asyncio.create_task(b.forward(a))]
        await asyncio.wait_for(asyncio.gather(*(p.ready.wait() for p in peers)),12)
        await asyncio.gather(*(p.stream() for p in peers))
        for t in tasks:
            if t.done():
                t.result()
        print('Received', [dict(p.received) for p in peers], flush=True)
        assert all(p.received['routed'] and p.received['audio']>=10 and (not video or p.received['video']>=3) for p in peers)
    finally:
        for t in tasks:
            t.cancel()
        await asyncio.gather(*(p.rtc.stop(p.uid) for p in peers),return_exceptions=True)


if __name__ == '__main__':
    asyncio.run(test('--video' in sys.argv))

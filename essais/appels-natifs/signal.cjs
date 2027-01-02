// Offline integration test. Each peer has its own native RingRTC instance.
// Only the fixture below can connect them. No Signal accounts or servers.
'use strict'
const { fork, execFileSync } = require('node:child_process')
const { randomUUID, generateKeyPairSync } = require('node:crypto')
const assert = require('node:assert/strict')
const { resolve } = require('node:path')

function roundtrip(to, message) {
  function go(binary, test, obj) {
    const data = execFileSync('.cache/'+binary+'.test', ['-test.run=^TestNative'+test+'$'], {
      env: {...process.env, JASETTE_TEST_BRIDGE:'signal'},
      input: JSON.stringify(obj)+'\n', encoding:'utf8', timeout:5000
    })
    return JSON.parse(data.split('\n')[0])
  }
  const encode = ({callId,opaque,...rest}) => ({
    ...rest, id:BigInt.asUintN(64,callId).toString(),
    ...(opaque ? {opaque:Buffer.from(opaque).toString('base64')} : {})
  })
  const decode = ({id,opaque,...rest}) => ({
    ...rest, callId:BigInt(id),
    ...(opaque ? {opaque:Buffer.from(opaque,'base64')} : {})
  })
  const types = ['offer','answer','busy','hangup']
  const input = {destinationDeviceId:message.destinationDeviceId}
  for (const key of types) if (message[key]) input[key]=encode(message[key])
  if (message.iceCandidates) input.iceUpdate=message.iceCandidates.map(encode)
  const wire = go('pont-signal', 'SignalCodec', input)
  const frame = go('serveur', 'CallRouter', {to,data:wire})
  assert.deepEqual(frame, JSON.parse(JSON.stringify(input)))
  const output = {destinationDeviceId:frame.destinationDeviceId}
  for (const key of types) if (frame[key]) output[key]=decode(frame[key])
  if (frame.iceUpdate) output.iceCandidates=frame.iceUpdate.map(decode)
  return output
}

function startPeer() {
  assert.match(process.env.PULSE_SERVER, /^unix:\/tmp\/jasette-rtc-[a-zA-Z0-9_-]+\/[01]\/pulse$/)
  const { RingRTC: rtc, CallState, VideoPixelFormatEnum, DataMode } =
    require(resolve('.cache/ring/node_modules/@signalapp/ringrtc'))
  const send = (action, fields = {}) => process.send({ action, ...fields })
  let call, self, other, video
  let frames = 0
  rtc.handleIncomingCall = async c => {
    assert.equal(c.remoteUserId, other.id)
    assert.equal(c.isVideoCall, video)
    send('incoming')
    return true
  }
  rtc.handleStartCall = async c => {
    call = c
    await rtc.setAudioInputById('microphone')
    await rtc.setAudioOutputById('output')
    c.setOutgoingAudioMuted(false)
    c.handleStateChanged = () => {
      send('state', { state: c.state })
      if (c.state === CallState.Accepted) {
        c.setOutgoingAudioMuted(false)
        if (!video) return
        c.setOutgoingVideoMuted(false)
        const w = 320, h = 240
        const raw = Buffer.alloc(w * h * 3 / 2, 128), decoded = Buffer.alloc(w*h*4)
        const interval = setInterval(() => {
          if (call.state !== CallState.Accepted) return clearInterval(interval)
          raw.fill(60 + frames % 128, 0, w * h)
          call.sendVideoFrame(w, h, VideoPixelFormatEnum.I420, raw)
          const size = call.receiveVideoFrame(decoded, w, h)
          if (size && ++frames === 5) send('decoded', {size})
        }, 66)
      }
    }
    rtc.proceed(c.callId, {iceServers: [], hideIp: false, dataMode: DataMode.Normal})
    return true
  }
  rtc.handleOutgoingSignaling = async (to, data) => {
    assert.equal(to, other.id)
    send('signal', {data})
    return true
  }
  rtc.handleSettleStartPlayback = async status => console.log('playback',status)
  rtc.handleSettleStartRecording = async status => console.log('record',status)
  rtc.handleLogMessage = (level, file, line) => {
    if (level === 1 && process.env.TEST_VERBOSE) console.error(file, line)
  }
  process.on('message', m => {
    if (m.action === 'init') {
      self = m.self
      other = m.other
      video = m.video
      rtc.setSelfUuid(Buffer.from(self.id.replaceAll('-',''), 'hex'))
      send('ready')
    } else if (m.action === 'dial') {
      call = rtc.startOutgoingCall(other.id, video, self.device)
    } else if (m.action === 'signal') {
      rtc.handleCallingMessage(m.data, {
        remoteUserId: other.id, remoteDeviceId: other.device, localDeviceId: self.device,
        ageSec: 0, receivedAtCounter: 1, receivedAtDate: Date.now(),
        senderIdentityKey: other.pub, receiverIdentityKey: self.pub,
      })
    } else if (m.action === 'accept') call.accept()
    else if (m.action === 'end') call.hangup()
    else if (m.action === 'exit') process.exit(0)
  })
  process.on('disconnect', () => process.exit(0))
}

function fixture() {
  const dir = process.env.RTC_FIXTURE
  assert.match(dir, /^\/tmp\/jasette-rtc-[a-zA-Z0-9_-]+$/)
  const video = process.argv.includes('--video')
  const people = [1,2].map(device => ({
    id:randomUUID(), device,
    pub:generateKeyPairSync('x25519').publicKey.export({type:'spki',format:'der'}).subarray(-32)
  }))
  const peers = [0,1].map(i => fork(__filename, ['peer'], {
    serialization:'advanced', env: {...process.env, PULSE_SERVER:'unix:'+dir+'/'+i+'/pulse',
      PULSE_SOURCE:'microphone', PULSE_SINK:'output', XDG_RUNTIME_DIR:dir+'/'+i,
      ALSA_CONFIG_PATH:'/dev/null', HOME:dir+'/'+i}
  }))
  const ready = new Set(), connected = new Set(), decoded = new Set()
  let ending = false, done = false, routed = 0
  const ended = new Set()
  function finish(ok) {
    if (done) return
    done = true
    clearTimeout(timer)
    for (const p of peers) if (p.connected) p.send({action:'exit'})
    console.log('Routed',routed,'frames')
    console.log(ok ? 'RingRTC OK' : 'RingRTC FAILED')
    process.exitCode = ok ? 0 : 1
  }
  const timer = setTimeout(() => finish(false), 20000)
  peers.forEach((p,i) => {
    p.on('exit', () => { if (!done) finish(false) })
    p.on('message', m => {
      if (done) return
      if (m.action === 'signal') {
        const data = roundtrip(1-i,m.data)
        routed++
        peers[1-i].send({action:m.action,data})
        return
      }
      console.log(i, m.action, m.state || m.size || '')
      if (m.action === 'ready' && ready.add(i).size === 2) peers[0].send({action:'dial'})
      if (m.state === 'ringing' && i === 1) p.send({action:'accept'})
      if (m.state === 'connected') connected.add(i)
      if (m.action === 'decoded') decoded.add(i)
      if (!ending && connected.size === 2 && (!video || decoded.size === 2)) {
        ending = true
        setTimeout(() => peers[0].send({action:'end'}), 4200)
      }
      if (m.state === 'ended' && ended.add(i).size === 2) finish(ending && routed >= 2)
    })
    p.send({action:'init', self:people[i], other:people[1-i], video})
  })
}
if (process.argv[2] === 'peer') startPeer()
else fixture()

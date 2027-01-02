// Per-call RingRTC endpoint. Stdin/stdout are private to the Qt call window.
'use strict'
const {RingRTC: rtc, CallState, DataMode, VideoPixelFormatEnum} = require('@signalapp/ringrtc')
const {createInterface} = require('node:readline')
let init, call, muted=false, camera=true, closing=false, started=false, timer
function send(action, data={}) {
  if (!closing) process.stdout.write(JSON.stringify({action,...data})+'\n')
}
function finish() {
  if (closing) return
  send('closed')
  closing=true
  clearInterval(timer)
  try { call?.hangup() } catch {}
  setTimeout(()=>process.exit(0),50)
}
function toSignal(m) {
  const item = ({callId,opaque,...rest})=>({...rest,id:BigInt.asUintN(64,callId).toString(),
    ...(opaque?{opaque:Buffer.from(opaque).toString('base64')}:{})})
  const data={destinationDeviceId:m.destinationDeviceId}
  for(const key of ['offer','answer','busy','hangup']) if(m[key]) data[key]=item(m[key])
  if(m.iceCandidates) data.iceUpdate=m.iceCandidates.map(item)
  return data
}
function fromSignal(m) {
  const item = ({id,opaque,...rest})=>({...rest,callId:BigInt(id),
    ...(opaque?{opaque:Buffer.from(opaque,'base64')}:{})})
  const data={destinationDeviceId:m.destinationDeviceId}
  for(const key of ['offer','answer','busy','hangup']) if(m[key]) data[key]=item(m[key])
  if(m.iceUpdate) data.iceCandidates=m.iceUpdate.map(item)
  return data
}
rtc.handleOutgoingSignaling=async(to,m)=>{
  if (!init || to!==init.remote || closing) return false
  send('native',{native_data:{op:'signal',message:toSignal(m)}})
  return true
}
rtc.handleIncomingCall=async c=>init.incoming && c.remoteUserId===init.remote && c.isVideoCall===init.video
rtc.handleRejectedIncomingCallRequest=finish
rtc.handleStartCall=async c=>{
  try {
    call=c
    const mic=rtc.getAudioInputs()?.defaults.device
    const speaker=rtc.getAudioOutputs()?.defaults.device
    if (!mic||!speaker) throw Error('audio')
    await rtc.setAudioInputById(mic.uniqueId)
    await rtc.setAudioOutputById(speaker.uniqueId)
    c.setOutgoingAudioMuted(muted)
    c.handleStateChanged=()=>{
      if (c.state===CallState.Ringing && c.isIncoming) c.accept()
      if (c.state===CallState.Ended) finish()
      if (c.state!==CallState.Accepted || started) return
      started=true
      send('connected')
      if (!init.video) return
      c.setOutgoingVideoMuted(!camera)
      const buf=Buffer.alloc(1280*720*4)
      timer=setInterval(()=>{
        if(process.stdout.writableNeedDrain) return
        const size=c.receiveVideoFrame(buf,1280,720)
        if(size){
          const [w,h]=size
          send('pixels',{w,h,pixels:buf.subarray(0,w*h*4).toString('base64')})
        }
      },66)
    }
    rtc.proceed(c.callId,{iceServers:init.ice,hideIp:true,dataMode:DataMode.Normal})
    return true
  }catch {finish();return false}
}
function receive({op,body}) {
  if (closing) return
  switch(op){
    case 'init':
      if(init) throw Error('duplicate')
      init=body
      rtc.setSelfUuid(Buffer.from(init.local.replaceAll('-',''),'hex'))
      if(!init.incoming) call=rtc.startOutgoingCall(init.remote,init.video,init.device)
      break
    case 'signal':
      rtc.handleCallingMessage(fromSignal(body.message),{
        remoteUserId:init.remote,remoteDeviceId:body.source,localDeviceId:init.device,
        ageSec:body.age,receivedAtCounter:1,receivedAtDate:Date.now(),
        senderIdentityKey:Buffer.from(init.sender,'base64'),
        receiverIdentityKey:Buffer.from(init.receiver,'base64')
      })
      break
    case 'mute':muted=body;call?.setOutgoingAudioMuted(muted);break
    case 'camera':camera=body;if(init?.video)call?.setOutgoingVideoMuted(!camera);break
    case 'pixels':
      if(started&&init.video&&camera){
        const frame=Buffer.from(body,'base64')
        if(frame.length===320*240*4)call.sendVideoFrame(320,240,VideoPixelFormatEnum.Rgba,frame)
      }
      break
    case 'close':finish()
  }
}
const input=createInterface({input:process.stdin})
input.on('line',line=>{try{receive(JSON.parse(line))}catch{finish()}})
input.on('close',finish)
process.on('SIGTERM',finish)
process.stdout.on('error',()=>process.exit(1))

import {test} from 'node:test'
import assert from 'node:assert/strict'
import {grok,personnel,reponses} from './grok-bot.mjs'
import {fil,bulles,verifierAccueil} from './muse.mjs'

const bot={id:'bot',sessionId:'',kind:'AGENT',viewerIsOwner:true}
test('seul le bot personnel unique peut être connecté',()=>{
  assert.equal(personnel({bots:[bot,{...bot,kind:'ROOM'}]}),bot)
  for(const bots of [[bot,bot],[],[{...bot,viewerIsOwner:false}]]) assert.throws(()=>personnel({bots}))
  assert.throws(()=>personnel({bots:[bot],truncated:true}))
})
test('texte entrant après connexion, ordre sur 64 bits',()=>{
  const msg=seq=>({entryId:seq,seq,body:{kind:'send-message',message:{type:'text',content:seq}}})
  const res=reponses([msg('9007199254740993'),msg('9007199254740992'),msg('4'),{seq:'5',body:{kind:'tool'}}],'4')
  assert.deepEqual(res.map(m=>m.text),['9007199254740992','9007199254740993'])
})
test('session épinglée et confirmation de livraison',async()=>{
  let delivery='refused'
  class Client{
    async listBots(){return {bots:[bot]}}
    async sendMessage(r){assert.equal(r.botId,bot.id);return {...r,delivery}}
  }
  const session={room:'["bot",""]',botId:'bot'}
  const pilote=await grok({session},Client)
  await assert.rejects(pilote.executer({text:'test'}))
  delivery='accepted-box'
  assert.ok((await pilote.executer({text:'test'})).id)
  await assert.rejects(grok({session:{...session,room:'autre'}},Client))
})
test('Muse limite le fil et distingue deux réponses identiques',()=>{
  for (const url of ['https://muse.ai/?thread=x','https://muse.ai.evil/thread/a','http://muse.ai/thread/a','https://muse.ai/thread/abc/other']) assert.throws(()=>fil(url))
  assert.equal(fil('https://muse.ai/thread/abc?x=1'),'https://muse.ai/thread/abc')
  const m={role:'assistant',texte:'ok'}
  const [a,b]=bulles([m,m])
  assert.notEqual(a.id,b.id)
  assert.equal(a.id,bulles([m])[0].id)
})

test('Muse accepte le fil principal et vérifie son historique au redémarrage',()=>{
  assert.equal(fil('https://muse.ai/'),'https://muse.ai/')
  const rows=[{role:'user',texte:'premier message'}]
  const session={reperes:bulles(rows).map(m=>m.id)}
  verifierAccueil(session,rows)
  assert.throws(()=>verifierAccueil(session,[]))
  assert.throws(()=>verifierAccueil(session,[{role:'user',texte:'autre conversation'}]))
})

test('Muse transmet deux cycles par le socket privé sans démarrer Chrome',async t=>{
  const {createServer}=await import('node:net')
  const {spawn}=await import('node:child_process')
  const {mkdtemp,rm}=await import('node:fs/promises')
  const {once}=await import('node:events')
  const {createInterface}=await import('node:readline')
  const {fileURLToPath}=await import('node:url')
  const dir=await mkdtemp('/tmp/jas-muse-')
  const server=createServer(socket=>socket.pipe(socket))
  t.after(async()=>{server.close();await rm(dir,{recursive:true,force:true})})
  server.listen(dir+'/relais.sock')
  await once(server,'listening')
  const enfant=spawn(process.execPath,[fileURLToPath(new URL('./muse.mjs',import.meta.url)),dir])
  t.after(()=>enfant.kill())
  const lines=createInterface({input:enfant.stdout})
  for(const text of ['','message simulé']) {
    const ligne=JSON.stringify({room:'ici',text})
    const retour=once(lines,'line',{signal:AbortSignal.timeout(4000)})
    enfant.stdin.write(ligne+'\n')
    assert.deepEqual(await retour,[ligne])
  }
  enfant.stdin.end()
})

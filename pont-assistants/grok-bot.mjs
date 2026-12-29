import {GrokBotClient, createLogin, pollLogin} from './sdk/sdk.mjs'
import {servir, erreur} from './protocole.mjs'
import {execFileSync} from 'node:child_process'
import {randomUUID} from 'node:crypto'
import {pathToFileURL} from 'node:url'

export function personnel({bots,truncated}, id) {
  const choix = bots.filter(b => b.viewerIsOwner && b.id && typeof b.sessionId==='string' &&
    ['AGENT','1','GROK_BOT_AGENT_KIND_AGENT'].includes(b.kind) && (!id || b.id === id))
  if (truncated || choix.length !== 1) throw Error()
  return choix[0]
}

export function reponses(entries, debut) {
  return entries.filter(e => BigInt(e.seq)>BigInt(debut) && e.entryId &&
      e.body?.kind==='send-message' && e.body.message?.type==='text' &&
      typeof e.body.message.content==='string')
    .sort((a,b)=>BigInt(a.seq)<BigInt(b.seq)?-1:1)
    .map(e=>({id:e.entryId,text:e.body.message.content}))
}

export async function grok({session,enregistrer}, Client=GrokBotClient) {
  let auth = session?.auth
  if (!session) {
    const flow = createLogin()
    if (process.argv[4]==='menu') {
      if (new URL(flow.loginUrl).origin!=='https://cursor.com') throw Error()
      execFileSync('xdg-open',[flow.loginUrl],{stdio:'ignore'})
    } else console.log(flow.loginUrl)
    const {accessToken,selectedTeamId} = await pollLogin(flow)
    auth = {accessToken,teamId:selectedTeamId ?? undefined}
  }
  const client = new Client(auth)
  const bot = personnel(await client.listBots({includeTeamAgents:false}), session?.botId)
  const cible = {botId:bot.id, sessionId:bot.sessionId}
  const room = JSON.stringify([bot.id,bot.sessionId])
  if (!session) {
    const {entries} = await client.listTranscript({...cible,limit:1})
    await enregistrer({auth,...cible,room,debut:entries[0]?.seq ?? '0'})
    console.log('Grok Bot connecté')
    return
  }
  if (session.room !== room) throw Error()
  return {async executer({text}) {
    if (text) {
      const res = await client.sendMessage({...cible,text,messageId:randomUUID()})
      if (!['accepted-box','accepted-temporal','duplicate'].includes(res.delivery)) throw Error()
      return {nom:bot.name,id:res.messageId}
    }
    const {entries} = await client.listTranscript({...cible,limit:50})
    return {nom:bot.name,messages:reponses(entries,session.debut)}
  }}
}
if (import.meta.url === pathToFileURL(process.argv[1]).href) servir(grok).catch(erreur)

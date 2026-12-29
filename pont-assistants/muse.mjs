import {writeFileSync,existsSync} from 'node:fs'
import {createConnection} from 'node:net'
import {chromium} from 'playwright-core'
import {createHash,randomUUID} from 'node:crypto'
import {join} from 'node:path'
import {pathToFileURL} from 'node:url'
import {createInterface} from 'node:readline/promises'
import {servir,erreur} from './protocole.mjs'

export function fil(url) {
  const u=new URL(url)
  if (u.href==='https://muse.ai/') return u.href
  if (u.origin!=='https://muse.ai' || u.username || u.password ||
      !/^\/thread\/[A-Za-z0-9_-]+\/?$/.test(u.pathname)) throw Error()
  return u.origin+u.pathname.replace(/\/$/,'')
}

const editeur='[data-lexical-editor="true"]:visible, [data-hatch-composer-root] textarea:visible, [data-hatch-composer-root] [contenteditable="true"]:visible'
const attente='[data-testid="hatch-composer-stop-button"], [data-hatch-composer-approval-stack], [data-testid="assistant-response-error-notice"]'
const normaliser=s=>s.trim().replace(/\s+/g,' ')
async function lire(p,room) {
  if (fil(p.url())!==room) throw Error()
  const rows=await p.locator('[data-message-item]').evaluateAll(nodes=>nodes.map(n=>({
    role:n.getAttribute('data-message-role'),
    texte:n.innerText.replace(/^(You:|User message:|Assistant message:)\s*/i,'').trim(),
  })))
  if (fil(p.url())!==room) throw Error()
  return rows
}

export function bulles(rows) {
  const vus=new Map()
  return rows.map(({role,texte})=>{
    const cle=createHash('sha256').update(JSON.stringify([role,texte])).digest('hex')
    const n=(vus.get(cle)||0)+1
    vus.set(cle,n)
    return {id:cle+'-'+n,text:texte,role}
  })
}

// The main chat has no thread ID. Refuse a fresh profile or different history.
export function verifierAccueil(session,rows) {
  if (!bulles(rows).some(m=>m.role==='user' && session.reperes?.includes(m.id))) throw new Error('MUSE_FIL')
}

let etape='session'
function diagnostic(e) {
  let cause='autre'
  for (const mot of ['No usable sandbox','NoNewPrivs','setuid sandbox','SUID sandbox','Failed to move to new namespace','Operation not permitted','Permission denied','Missing X server','zygote_host_impl_linux','sandbox','SingletonLock','profile in use','Timeout','ERR_','Target closed','strict mode violation','MUSE_FIL','MUSE_EDITEUR','MUSE_VIDE','EACCES','ENOENT','Operation not permitted']) {
    if(e.message?.includes(mot)){cause=mot;break}
  }
  try {writeFileSync(join(process.argv[2],'etat.txt'),etape+' '+cause+'\n',{mode:0o600})}catch{}
}
async function muse({session,dossier,enregistrer}) {
  etape="chrome"
  const ctx=await chromium.launchPersistentContext(join(dossier,'profil'),{
    channel:'chrome',headless:!!session,chromiumSandbox:true,acceptDownloads:false,
  })
  let p=ctx.pages()[0] ?? await ctx.newPage()
  p.setDefaultTimeout(12000)
  try {
    etape="navigation"
    await p.goto(session?fil(session.room):'https://muse.ai/',{waitUntil:'domcontentloaded'})
    if (!session) {
      if(process.argv[4]==='menu'){
        const rl=createInterface({input:process.stdin})
        console.log('relier')
        let accord=false
        try {
          for await (const ligne of rl) { accord=ligne==='oui'; break }
        } finally {rl.close()}
        if (!accord) { process.exitCode=3; await ctx.close(); return }
      } else {
      const rl=createInterface({input:process.stdin,output:process.stdout})
      try {
        await rl.question('Connecte-toi dans la fenêtre Muse de Jasette. Ouvre le fil personnel à synchroniser, puis appuie sur Entrée ici. ')
      } finally {rl.close()}
      }
      // The provider may finish sign-in in another tab. Never guess between chats.
      const pages=ctx.pages().filter(pg=>{try {return !!fil(pg.url())}catch{return false}})
      if (pages.length!==1) throw new Error('MUSE_FIL')
      p=pages[0]
      const room=fil(p.url())
      await p.locator(editeur).waitFor().catch(()=>{throw new Error('MUSE_EDITEUR')})
      await p.locator('[data-message-item][data-message-role="user"]').first().waitFor({state:'attached',timeout:5000}).catch(()=>{})
      const items=bulles(await lire(p,room))
      const reperes=items.filter(r=>r.role==='user' && r.text).slice(-10).map(r=>r.id)
      if (!reperes.length) throw new Error('MUSE_VIDE')
      await ctx.close()
      await enregistrer({room,reperes,anciens:items.map(m=>m.id)})
      console.log('Muse connecté')
      return
    }
    etape="editeur"
    p.on('framenavigated', frame=>{
      if (frame===p.mainFrame() && etape==='editeur' && !p.url().startsWith('https://muse.ai/')) etape="auth"
    })
    await p.locator(editeur).waitFor()
    etape="historique"
    const {room,anciens}=session
    if (room==='https://muse.ai/') {
      await p.locator('[data-message-item][data-message-role="user"]').first().waitFor({state:'attached'})
      verifierAccueil(session,await lire(p,room))
    }
    etape="lecture"
    const verifier=()=>{if(fil(p.url())!==room) throw Error()}
    let precedent=''
    return {fermer:()=>ctx.close(),async executer({text}) {
      verifier()
      const input=p.locator(editeur)
      if (!(await input.isVisible())) throw Error()
      const rows=await lire(p,room)
      if (await p.locator(attente).filter({visible:true}).count()) {
        precedent=''
        if (text) throw Error()
        return {}
      }
      if (!text) {
        const items=bulles(rows).filter(m=>m.text && m.role==='assistant' && !anciens.includes(m.id)).slice(-50)
        const cle=JSON.stringify(items.map(m=>m.id))
        const stable=cle===precedent
        precedent=cle
        return {messages:stable?items:[]}
      }
      if (await input.evaluate(n=>(n.value??n.innerText).trim())) throw Error()
      const copies=liste=>liste.filter(r=>r.role==='user' && normaliser(r.texte)===normaliser(text)).length
      const avant=copies(rows)
      verifier()
      await input.fill(text)
      verifier()
      await input.press('Enter')
      for (let i=0;i<40;i++) {
        await p.waitForTimeout(300)
        if (copies(await lire(p,room))>avant && !(await p.locator('[data-testid="assistant-response-error-notice"]').count())) {
          precedent=''
          return {id:randomUUID()}
        }
      }
      throw Error()
    }}
  } catch(e){ await ctx.close();throw e }
}
function demarrer() {
  const canal=join(process.argv[2],'relais.sock')
  if (!process.argv[3] && existsSync(canal)) {
    const client=createConnection(canal)
    client.on('error',()=>process.exit(1))
    client.on('close',()=>process.exit(0))
    process.stdin.pipe(client).pipe(process.stdout)
    return
  }
  servir(muse).catch(e=>{
  if (process.argv[4]==='menu') {
    process.exitCode=({MUSE_FIL:41,MUSE_EDITEUR:42,MUSE_VIDE:43})[e.message] || 1
  } else {diagnostic(e); erreur()}
})
}
if (import.meta.url===pathToFileURL(process.argv[1]).href) demarrer()

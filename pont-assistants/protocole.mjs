import {createInterface} from 'node:readline'
import {mkdir, readFile, writeFile, rename, stat} from 'node:fs/promises'
import {join} from 'node:path'

process.umask(0o077)
export async function servir(initialiser) {
  const dossier = process.argv[2]
  const fichier = join(dossier, 'session.json')
  await mkdir(dossier, {recursive:true, mode:0o700})
  const enregistrer = async session => {
    await writeFile(fichier+'.tmp', JSON.stringify(session), {mode:0o600})
    await rename(fichier+'.tmp', fichier)
  }
  const connexion = process.argv[3] === 'connexion'
  const session = connexion ? null : JSON.parse(await readFile(fichier,'utf8'))
  const pilote = await initialiser({session, dossier, enregistrer})
  if (connexion) return
  const stamp = (await stat(fichier)).ino
  try {
    for await (const line of createInterface({input: process.stdin})) {
      if ((await stat(fichier)).ino !== stamp) throw Error()
      const req = JSON.parse(line)
      if (req.room && req.room !== session.room) throw Error()
      const res = await pilote.executer(req)
      console.log(JSON.stringify({...res, room:session.room, ok:true}))
    }
  } finally { await pilote.fermer?.() }
}

export function erreur() {
  if (process.argv[3] === 'connexion') console.error("Connexion non confirmée. Vérifie le compte et l’assistant.")
  else console.log('{"ok":false}')
  process.exit(1)
}

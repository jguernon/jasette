// Reference peer for essais/appels.py. No network, account or persistent media.
const { createRequire } = require('node:module')
const { resolve } = require('node:path')
const fromCache = createRequire(resolve('.cache/jingle-ref/test.cjs'))
const { JXT, Namespaces } = fromCache('stanza')
const protocol = fromCache('stanza/protocol').default
const { importFromSDP, exportToSDP } = fromCache('stanza/jingle/sdp/Intermediate')
const { convertIntermediateToRequest, convertRequestToIntermediate } = fromCache('stanza/jingle/sdp/Protocol')
const registry = new JXT.Registry()
registry.define(protocol)
const input = require('node:fs').readFileSync(0, 'utf8')
const [mode, role] = process.argv.slice(2)
if (mode === 'encode') {
    const jingle = convertIntermediateToRequest(importFromSDP(input), role, Namespaces.NS_JINGLE_ICE_UDP_1)
    jingle.sid = 'test'
    jingle.action = role === 'initiator' ? 'session-initiate' : 'session-accept'
    for (const content of jingle.contents) content.creator = 'initiator'
    process.stdout.write(registry.export('iq', {type: 'set', id: 'test', jingle}).toString())
} else {
    const {jingle} = registry.import(JXT.parse(input))
    const session = convertRequestToIntermediate(jingle, role)
    process.stdout.write(exportToSDP(session))
}

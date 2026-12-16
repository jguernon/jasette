# mautrix-meta d5e808ce0, patched for Jasette

Copy of github.com/mautrix/meta at commit d5e808ce0 (2026-12-02, « msgconv/ig:
return not found when a shared story isn't available (#698) »), the last
upstream commit whose go.mod still uses a maunium.net/go/mautrix from before
the jsonv2 switch (02fe6f056d3e). Our builds do not set GOEXPERIMENT=jsonv2.
The next upstream commit (c6d3b6f0e) moves to jsonv2.

Used by ../../go.mod (pont-meta) and ../../../pont-ig/go.mod through
`replace go.mau.fi/mautrix-meta => …/tiers/mautrix-meta`. Only pkg/messagix
and pkg/instameow (and what they import) are compiled; the Matrix connector
is kept as is but not built. The Flatpak manifest vendors pkg/ by hand
(flatpak/net.jasette.Jasette.yml, before the bridges loop).

Upstream commits cherry-picked on top, in this order (`git cherry-pick -x`):

- 0896a5760 e2ee-register: register without fetching ICDC (#718): Meta now
  answers 404 to fb_icdc_fetch, so no new encrypted Messenger device could
  register.
- 142bb8132 directmedia,securehistory: resign expired encrypted media urls and
  decrypt echo gifs as video (#684)
- 2a6a2f628 backfill_e2ee: keep archived messages with bad supplementals and
  stop mangling edits and system entries (#686)
- ce428a3d3 securehistory: queue sent-message history uploads and use meta's
  roster hash (#687). Conflict in pkg/connector/client.go (fields from
  commits we don't take) resolved by keeping only `historyUploads`.
  API change: UploadSentMessage → UploadSentMessages with caller-supplied
  Recipients (pont-meta/history.go adapted).
- 8c8f17932 history: fill encrypted backfill gaps and stop archive rejection
  loops (#690)
- 2a7abfac4 instameow,messagix: pass dgw socket as parameter to OnConnect
  (#724). dgw.SocketOptions.OnConnect now takes the *dgw.Socket
  (presence_flux.go adapted in pont-meta and pont-ig).
- 678c00fb0 messagix: don't panic building the client payload after the device
  was logged out (#752)

whatsmeow is ahead of upstream's go.mod: c5dbcc1 (2026-12-16, « binary: decode
nibble 12 as colon »), as in pont-wa, for the encrypted threads.

Already in the base: 4e0de0865 (rupload for Instagram uploads, #618),
efc4c9222 (#538), 13c9976cf (#696), 5efdbf5b5 (#692), 90e75ed65 and #628 (ccfd25d, which goes back to REST for media info).

When upgrading past the jsonv2 switch (GOEXPERIMENT=jsonv2 in every build),
drop this copy and the `replace` lines.

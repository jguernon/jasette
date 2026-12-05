module jasette/pont-discord

go 1.26.8

require (
	github.com/bwmarrin/discordgo v0.27.0
	github.com/coder/websocket v1.8.14
	github.com/imroc/req/v3 v3.60.0
	github.com/refraction-networking/utls v1.8.2
	github.com/rs/zerolog v1.35.1
)

require (
	github.com/andybalholm/brotli v1.2.2 // indirect
	github.com/google/go-querystring v1.2.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/icholy/digest v1.2.0 // indirect
	github.com/klauspost/compress v1.19.2 // indirect
	github.com/mattn/go-colorable v0.1.14 // indirect
	github.com/mattn/go-isatty v0.0.20 // indirect
	github.com/quic-go/qpack v0.6.0 // indirect
	github.com/quic-go/quic-go v0.61.0 // indirect
	golang.org/x/crypto v0.54.0 // indirect
	golang.org/x/net v0.57.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
	golang.org/x/text v0.40.0 // indirect
)

// The discordgo version modified by mautrix-discord (web client, remote auth),
// at the head of its beeper branch (refreshed token in READY, faster heartbeat
// loss detection, 429s without JSON, GIF stickers).
replace github.com/bwmarrin/discordgo => github.com/beeper/discordgo v0.0.0-20261201115944-c8e850548a0d

// Like mautrix-discord: req with an up-to-date Chrome TLS fingerprint.
replace github.com/imroc/req/v3 => github.com/beeper/req/v3 v3.0.0-20260808092221-1540c0bf3d1a

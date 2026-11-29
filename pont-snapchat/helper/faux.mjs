// Jasette — Snapchat helper: an OFFLINE fake of the snapcap-native surface
// the helper uses. Never touches the network. Selected by `--fake`
// (smoke tests, CI, the Go bridge's tests).
//
// JASETTE_SNAPCHAT_FAUX picks a scenario:
//   ok (default)  login works; 3 conversations; history with a duplicate
//   auth          authenticate() fails like an expired cookie (SSO 401)
//   locked        authenticate() fails with « access temporarily disabled »
//   locked_send   login works, sendText() then fails with a lock
//   demande       one received friend request (Inconnue Test)
//   expire        the bearer is "an hour old": listConversations answers 401
//                 until the token is renewed (_jasetteMint)
//   expire_mort   same, and the renewal is refused (cookie really gone)
//   demande_live  a friend request pushed after start

const CONVS = [
  { conversationId: "11111111-1111-4111-8111-111111111111", type: 5, participants: ["self-0000", "amie-0001"] },
  { conversationId: "22222222-2222-4222-8222-222222222222", type: 13, participants: ["self-0000", "amie-0001", "ami-0002"] },
  { conversationId: "33333333-3333-4333-8333-333333333333", type: 5, participants: ["self-0000", "ami-0002"] },
];

export const NOUVEL_AMI = "55555555-5555-4555-8555-555555555555";
export const DEMANDEUR = "66666666-6666-4666-8666-666666666666";
export const NOUVELLE_CONV = "44444444-4444-4444-8444-444444444444";

function uuidBytes(u) {
  return Uint8Array.from(u.replace(/-/g, "").match(/../g).map((h) => parseInt(h, 16)));
}

const enc = new TextEncoder();

function plain(conv, id, sender, text, t, isSender = false) {
  return {
    content: enc.encode(text),
    isSender,
    contentType: 2,
    raw: { conversationId: conv, messageId: BigInt(id), senderId: sender, creationTimestamp: BigInt(t) },
  };
}

export class FakeSnapcapClient {
  constructor(opts) {
    if (!opts?.browser?.userAgent) throw new Error("SnapcapClient requires opts.browser.userAgent");
    this.opts = opts;
    this.scenario = process.env.JASETTE_SNAPCHAT_FAUX || "ok";
    this.calls = [];
    this.listeners = [];
    this.status = "Present";
    const self = this;
    this.accepted = false;
    this.mints = 0;
    this.fresh = !String(this.scenario).startsWith("expire");
    this.friendListeners = [];
    this.created = false;
    this.friends = {
      async refresh() {
        self.calls.push("friends.refresh");
      },
      async snapshot() {
        self.calls.push("friends.snapshot");
        const mutuals = [
          { userId: "amie-0001", username: "amie", displayName: "Amie Test" },
          { userId: "ami-0002", username: "ami", displayName: "Ami Test" },
          { userId: NOUVEL_AMI, username: "nouvel", displayName: "Nouvel Ami" },
        ];
        const received = [];
        if (self.scenario === "demande") {
          if (self.accepted) mutuals.push({ userId: DEMANDEUR, username: "inconnue", displayName: "Inconnue Test" });
          else received.push({ fromUserId: DEMANDEUR, fromUsername: "inconnue", receivedAt: new Date(1_780_000_500_000) });
        }
        return { mutuals, received, sent: [{ toUserId: "88888888-8888-4888-8888-888888888888" }] };
      },
      async getUsers(ids) {
        self.calls.push("friends.getUsers");
        return ids.map((userId) => ({
          userId,
          username: "inconnue",
          displayName: "Inconnue Test",
          bitmojiPublicInfo: { bitmojiAvatarId: "99999_1-s5", bitmojiSceneId: "" },
        }));
      },
      async search(query) {
        self.calls.push(`friends.search:${query}`);
        return [
          { userId: "77777777-7777-4777-8777-777777777777", username: "trouvee", displayName: "Trouvée Test" },
          { userId: NOUVEL_AMI, username: "nouvel", displayName: "Nouvel Ami" },
        ];
      },
      async sendRequest(id) {
        self.calls.push(`friends.sendRequest:${id}`);
      },
      async acceptRequest(id) {
        self.calls.push(`friends.acceptRequest:${id}`);
        self.accepted = true;
      },
      on(event, cb) {
        self.calls.push(`friends.on:${event}`);
        self.friendListeners.push(cb);
        if (self.scenario === "demande_live") {
          setTimeout(() => cb({ fromUserId: DEMANDEUR, fromUsername: "inconnue", fromDisplayName: "Inconnue Live" }), 50);
        }
        return () => {};
      },
      async list() {
        self.calls.push("friends.list");
        return [
          { userId: "amie-0001", username: "amie", displayName: "Amie Test" },
          { userId: "ami-0002", username: "ami", displayName: "Ami Test" },
        ];
      },
    };
    this.messaging = {
      on(event, cb) {
        self.calls.push(`on:${event}`);
        if (event !== "message") return () => {};
        self.listeners.push(cb);
        // History pump, like snapcap's first subscription (with a duplicate).
        setTimeout(() => {
          const base = 1_780_000_000_000;
          const hist = [
            plain(CONVS[0].conversationId, 101, "amie-0001", "Salut !", base),
            plain(CONVS[0].conversationId, 102, "self-0000", "Allô", base + 1000, true),
            plain(CONVS[0].conversationId, 101, "amie-0001", "Salut !", base), // duplicate
            plain(CONVS[1].conversationId, 201, "ami-0002", "Groupe", base + 2000),
          ];
          for (const m of hist) for (const l of self.listeners) l(m);
        }, 10);
        return () => {
          self.listeners = self.listeners.filter((l) => l !== cb);
        };
      },
      async listConversations() {
        self.calls.push("listConversations");
        if (!self.fresh) throw new Error("Messaging.grpcCall(BatchDeltaSync) status=401 grpc-status=null");
        return CONVS;
      },
      async sendText(conv, text) {
        self.calls.push("sendText");
        if (self.scenario === "locked_send") throw new Error("Your access is temporarily disabled");
        const id = 900 + self.calls.length;
        setTimeout(() => {
          for (const l of self.listeners) l(plain(conv, id, "self-0000", text, Date.now(), true));
        }, 5);
        return String(id);
      },
      async sendImage(_conv, _image, _opts) {
        self.calls.push("sendImage");
      },
      async setRead(_conv, _id) {
        self.calls.push("setRead");
      },
      async setTyping(_conv, _ms) {
        self.calls.push("setTyping");
      },
      // preparer.sh patch 5: the bundle's messaging session and realm. The
      // fake module 56639: fetchConversationByParticipants (NB) finds the
      // 1:1 conversation once createConversation (cK) ran.
      async _jasetteBundle() {
        const S = {
          async NB(_session, parts) {
            self.calls.push(`NB:${parts.map((p) => p.str).join(",")}`);
            return self.created ? [{ conversationType: 0, conversationId: { id: uuidBytes(NOUVELLE_CONV) } }] : [];
          },
          async cK(_session, parts, name, type, source) {
            self.calls.push(`cK:${parts.map((p) => p.str).join(",")}:${JSON.stringify(name)}:${type}:${source}`);
            self.created = true;
          },
        };
        return { session: {}, realm: { wreq: (id) => (id === "56639" ? S : undefined) } };
      },
    };
  }

  async authenticate() {
    this.calls.push("authenticate");
    if (this.scenario === "auth") {
      // What snapcap does when the cookie is refused: it falls through to
      // the password path, which our credential-less options make throw.
      throw new Error("Credentials require exactly one of: username, email, phone");
    }
    if (this.scenario === "locked") throw new Error("Access temporarily disabled for this account");
  }

  // The helper's renewal hook (the real one: snapcap's mintAndInitialize).
  async _jasetteMint(_reason) {
    this.calls.push("mint");
    this.mints++;
    if (this.scenario === "expire_mort") {
      const { HelperError } = await import("./protocole.mjs");
      throw new HelperError("auth", "Snap a refusé de renouveler le jeton");
    }
    this.fresh = true;
  }

  setStatus(s) {
    this.status = s;
  }
}

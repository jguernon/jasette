// Jasette — Snapchat helper: an OFFLINE fake of the snapcap-native surface
// the helper uses. Never touches the network. Selected by `--fake`
// (smoke tests, CI, the Go bridge's tests).
//
// JASETTE_SNAPCHAT_FAUX picks a scenario:
//   ok (default)  login works; 3 conversations; history with a duplicate
//   auth          authenticate() fails like an expired cookie (SSO 401)
//   locked        authenticate() fails with « access temporarily disabled »
//   locked_send   login works, sendText() then fails with a lock

const CONVS = [
  { conversationId: "11111111-1111-4111-8111-111111111111", type: 5, participants: ["self-0000", "amie-0001"] },
  { conversationId: "22222222-2222-4222-8222-222222222222", type: 13, participants: ["self-0000", "amie-0001", "ami-0002"] },
  { conversationId: "33333333-3333-4333-8333-333333333333", type: 5, participants: ["self-0000", "ami-0002"] },
];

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
    this.friends = {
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

  setStatus(s) {
    this.status = s;
  }
}

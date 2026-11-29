// Jasette — Snapchat helper: keeping Snap's bearer fresh.
//
// Snap's web bearer lives about an hour; Snap's page renews it
// (auth.refreshToken("token_expired")) and snapcap never does, so gRPC
// answered 401 after ~1 h and the session was wrongly wiped. Here:
//  - proactive: renewed when 50 min old (checked every minute), never more
//    often than that in normal operation; after a failed try, 5 min pause;
//  - reactive: a call refused with 401 → ONE renewal, then that call ONE more
//    time. A renewal refused by Snap (no ticket: the cookie is really gone)
//    is the genuine "log in again". Never a loop: if a renewal happened in
//    the last minute, a 401 is not retried.
// The renewal itself (mint) is injected: the helper uses snapcap's own
// cookie → SSO ticket → auth.initialize path, the one it runs at start.

export const REFRESH_AFTER_MS = 50 * 60_000;
export const RETRY_FAILED_MS = 5 * 60_000;
export const MIN_GAP_MS = 60_000;

/** A gRPC / duplex refusal for an expired bearer (not a lock, not a bad cookie). */
export function isExpired(err) {
  const m = String(err?.message ?? err ?? "");
  return /\b(status|HTTP)[= ]?401\b|grpc-status=16\b|unauthorized|token[_ ]expired/i.test(m);
}

export class Jeton {
  constructor({ mint, now = Date.now, log = () => {} }) {
    this.mint = mint;
    this.now = now;
    this.log = log;
    this.at = 0; // when the current bearer was issued (0: no session)
    this.lastTry = -Infinity;
    this.lastFailed = false;
    this.pending = undefined;
  }

  /** A bearer was just issued (authenticate() mints a fresh one at start). */
  issued() {
    this.at = this.now();
  }

  reset() {
    this.at = 0;
  }

  /** Is a proactive renewal due? */
  due() {
    if (!this.at || this.pending) return false;
    const t = this.now();
    if (this.lastFailed && t - this.lastTry < RETRY_FAILED_MS) return false;
    return t - this.at >= REFRESH_AFTER_MS;
  }

  /** One renewal (shared by concurrent callers). Throws what mint throws. */
  refresh(reason) {
    if (this.pending) return this.pending;
    this.lastTry = this.now();
    this.pending = (async () => {
      try {
        await this.mint(reason);
        this.at = this.now();
        this.lastFailed = false;
        this.log(`jeton Snap renouvelé (${reason}) / Snap token renewed`);
      } catch (e) {
        this.lastFailed = true;
        throw e;
      } finally {
        this.pending = undefined;
      }
    })();
    return this.pending;
  }

  /** fn(), and after an expired-bearer refusal: one renewal, fn() once more. */
  async call(fn) {
    try {
      return await fn();
    } catch (e) {
      if (!this.at || !isExpired(e)) throw e;
      // Renewed less than a minute ago and still refused: not an age problem.
      if (!this.pending && this.now() - this.lastTry < MIN_GAP_MS) throw e;
      await this.refresh("token_expired");
      return await fn();
    }
  }
}

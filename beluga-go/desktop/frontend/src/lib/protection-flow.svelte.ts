// "Protect this computer" and saving a recovery file, from the first question to the one-time code. It belongs to the
// app, not to the card that draws it: no tab change or redraw can lose work in progress, a passphrase or the code.
import { words, type Protection, type ProtectionActions } from "./protection";

export type Step = "idle" | "confirm" | "passphrase" | "working" | "saving" | "done" | "failed" | "back-in" | "opening" | "code";

interface Hooks {
  /** What the node reports now. */
  current: () => Protection | null;
  changed: (p: Protection) => void;
  /** A recovery file was saved, but nobody said its code is written down. Only this flag is stored, never the code. */
  pending: () => boolean;
  remember: (pending: boolean) => Promise<unknown>;
  /** The messages are open again: read what the node has now. */
  opened?: () => Promise<unknown>;
}

const errorText = (e: unknown): string => (e && typeof e === "object" && "message" in e ? String(e.message) : String(e));

export class ProtectionFlow {
  step: Step = $state("idle");
  passphrase = $state("");
  repeat = $state("");
  message = $state("");
  unchanged = $state(false);
  code = $state("");
  /** How many cards show this now. */
  watchers = $state(0);
  /** The outcome came while no card showed it. */
  unseen = $state(false);
  readonly actions: ProtectionActions;
  #hooks: Hooks;
  #recovering = false; // what failed, for "Try again"

  constructor(actions: ProtectionActions, hooks: Hooks) {
    this.actions = actions;
    this.#hooks = hooks;
  }

  get busy(): boolean {
    return this.step === "working" || this.step === "saving" || this.step === "opening" || this.step === "code";
  }
  get ready(): boolean {
    return this.passphrase.length >= 8 && this.passphrase === this.repeat;
  }

  /** A card shows this from now on; returns how to stop. */
  watch(): () => void {
    this.watchers++;
    this.unseen = false;
    return () => {
      if (--this.watchers) return;
      // A question or a message that was read. Work, a passphrase, a failure and the code stay.
      if (this.step === "confirm" || this.step === "done" || this.step === "back-in") this.step = "idle";
    };
  }

  #outcome(step: Step) {
    this.step = step;
    this.unseen = this.watchers === 0;
  }
  #failed(message: string, unchanged: boolean) {
    this.message = message;
    this.unchanged = unchanged;
    this.#outcome("failed");
  }
  #forget() {
    this.passphrase = this.repeat = "";
  }

  ask() {
    if (!this.busy) this.step = "confirm";
  }
  help() {
    if (!this.busy) this.step = this.step === "back-in" ? "idle" : "back-in";
  }
  /** "Not now", "OK". */
  leave() {
    if (this.busy) return;
    this.#forget();
    this.unseen = false;
    this.step = "idle";
  }
  retry() {
    if (this.step !== "failed") return;
    if (this.#recovering) return this.recovery();
    this.step = this.passphrase ? "passphrase" : "confirm"; // what was typed is still there
  }

  async protect() {
    if (this.busy || !this.actions.protect) return;
    const pass = this.step === "passphrase" ? this.passphrase : undefined;
    if (pass !== undefined && !this.ready) return;
    this.#recovering = false;
    this.step = "working";
    try {
      const r = await this.actions.protect(pass);
      if (r.ok) {
        this.#forget();
        this.#hooks.changed(r.protection);
        this.#outcome("done");
      } else if ("needsPassphrase" in r) {
        this.#outcome("passphrase");
      } else {
        this.#failed(r.message, r.unchanged);
      }
    } catch (e) {
      // The app couldn't tell what happened, so nothing is claimed about it.
      this.#failed(errorText(e), false);
    }
  }

  /** Locked messages: asks for the key again, or opens them with what was typed. */
  async unlock() {
    if (this.busy || !this.actions.unlock) return;
    const pass = this.passphrase || undefined;
    this.message = "";
    this.step = "opening";
    try {
      const r = await this.actions.unlock(pass);
      if (r.ok) {
        this.#forget();
        await this.#hooks.opened?.();
      } else this.message = !r.locked ? r.message : pass ? words.wrongPassphrase : words.stillLocked;
    } catch (e) {
      this.message = errorText(e);
    }
    this.step = "idle";
  }

  async recovery() {
    if (this.busy || !this.actions.saveRecovery) return;
    this.#recovering = true;
    this.step = "saving";
    const had = this.#hooks.pending();
    // First the flag: if the window closes at any moment from here, the next start says so. Without it no file is made,
    // whose code could be lost without a word.
    try {
      if (!had) await this.#hooks.remember(true);
    } catch (e) {
      return this.#failed(`${words.noReminder} ${errorText(e)}`, true);
    }
    const putBack = async () => {
      if (!had) await this.#hooks.remember(false).catch(() => {}); // at worst the next start asks once
    };
    let r: { code: string } | null;
    try {
      r = await this.actions.saveRecovery();
    } catch (e) {
      await putBack();
      return this.#failed(errorText(e), false);
    }
    if (!r) {
      await putBack();
      this.step = "idle";
      return;
    }
    this.code = r.code;
    this.step = "code";
    const p = this.#hooks.current();
    if (p) this.#hooks.changed({ ...p, backupMade: true });
  }

  /** "I wrote it down": the only way past the code. */
  async written() {
    if (this.step !== "code") return;
    this.code = "";
    this.step = "idle";
    await this.#hooks.remember(false).catch(() => {}); // at worst the next start asks again
  }
}

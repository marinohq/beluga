// What Settings says about how this computer keeps your messages. Pure functions over what the node reports: a state
// the page doesn't know, or none at all, shows nothing, so the app never claims a protection the node doesn't report.

/** node.info "protection" (spec/local-api.md once it lands). */
export type ProtectionState = "keyring" | "passphrase" | "none" | "key_missing";

export interface Protection {
  state: ProtectionState;
  backupMade: boolean | null; // null: the node doesn't say
}

const states: readonly string[] = ["keyring", "passphrase", "none", "key_missing"];

/** Reads the fields from node.info; null when the node doesn't report a state this page knows. */
export function readProtection(info: unknown): Protection | null {
  const o = (info ?? {}) as Record<string, unknown>;
  if (typeof o.protection !== "string" || !states.includes(o.protection)) return null;
  return { state: o.protection as ProtectionState, backupMade: typeof o.backup_made === "boolean" ? o.backup_made : null };
}

/** The answer to "Protect this computer". */
export type ProtectResult =
  | { ok: true; protection: Protection }
  | { ok: false; needsPassphrase: true } // this computer can't keep the key for you
  | { ok: false; message: string; unchanged: boolean }; // unchanged: the node itself said that nothing changed

/** The answer to "Try again" on locked messages. locked: no key, or the wrong passphrase; nothing else went wrong. */
export type UnlockResult = { ok: true } | { ok: false; locked: true } | { ok: false; locked: false; message: string };

/** What the page needs from the app. Without an action the card has no button for it. */
export interface ProtectionActions {
  /** In "key_missing": asks this computer for the key again, or opens with the passphrase. */
  unlock?: (passphrase?: string) => Promise<UnlockResult>;
  protect?: (passphrase?: string) => Promise<ProtectResult>;
  /** Asks where to save, saves, and gives the code that opens the file; null when the user changed their mind. */
  saveRecovery?: () => Promise<{ code: string } | null>;
}

export interface CardText {
  tone: "ok" | "warn";
  title: string;
  body: string;
  action: "protect" | "recovery" | "back-in" | null;
  label: string;
}

/** What a lock doesn't cover, said wherever one is claimed. */
const files = "Pictures and files you send or receive are not: they stay ordinary files.";

/** The words and the one action of each state. Nothing here promises more than the node does (ADR 0017). */
export function cardText(p: Protection): CardText {
  const recovery = { action: "recovery" as const, label: p.backupMade ? "Save a new recovery file" : "Save a recovery file" };
  switch (p.state) {
    case "keyring":
      return { tone: "ok", title: "Protected", body: `Your messages and contacts are locked on this computer, and its own password store keeps the key. ${files}`, ...recovery };
    case "passphrase":
      return { tone: "ok", title: "Protected with your passphrase", body: `Your messages and contacts are locked on this computer, and Beluga needs your passphrase to open them. ${files}`, ...recovery };
    case "none":
      return {
        tone: "warn",
        title: "Not protected",
        body: "Anyone who can copy this computer's files can read your messages and contacts.",
        action: "protect",
        label: "Protect this computer",
      };
    case "key_missing":
      return {
        tone: "warn",
        title: "Your messages are locked",
        body: "They are still on this computer, but Beluga couldn't get the key that opens them.",
        action: "back-in",
        label: "How to get back in",
      };
  }
}

/** The longer texts of the flow, together so that one test reads every claim. */
export const words = {
  confirm: `Beluga locks the messages and contacts that are already here. ${files} You keep chatting as before. It can take a minute; leave Beluga open until it says it is done.`,
  passphrase: "This computer can't keep the key for you, so Beluga will ask for a passphrase. A few words you will remember work best, at least 8 characters. Nobody can reset it: without it, only a recovery file brings your messages back.",
  done: `Your messages and contacts are locked on this computer. ${files}`,
  code: "Write this code down and keep it away from this computer. The recovery file opens only with it, and Beluga can't show it again.",
  codeHolds: "Contacts and messages come back as they were when you saved the file. Anything after that, and the files you sent or received, is not in it.",
  copied: "Other apps on this computer can read what you copy.",
  unlock: "If this computer asks for its password, type it there and try again.",
  unlockPassphrase: "Type the passphrase you chose for Beluga.",
  opening: "If this computer asks for its password, type it there.",
  stillLocked: "Still locked: this computer didn't give Beluga the key.",
  wrongPassphrase: "That passphrase doesn't open them.",
  restore: "If you saved a recovery file, restore it with its code: your contacts and messages come back, up to when you saved it.",
  noReminder: "Beluga couldn't keep a reminder about the code, so it made no recovery file.",
  nudge: "If this computer is lost or reset, the file brings back your contacts and messages, up to when you saved it.",
  reminder: "Beluga closed before you said you wrote down its code, and that code can't be shown again. Save a new file, unless you have the code.",
};

/** The first-run line, only when the node reports a state. */
export function firstRunLine(p: Protection | null): string {
  if (p?.state === "keyring" || p?.state === "passphrase") return "Your messages are locked on this computer.";
  if (p?.state === "none") return "Anyone who can copy this computer's files can read your messages.";
  return "";
}

/**
 * The one reminder to save a recovery file: after the first contact, only on a protected computer while the node says
 * there is none and the app can save one, never again once dismissed.
 */
export function showBackupNudge(p: Protection | null, contacts: number, dismissed: boolean, actions: ProtectionActions): boolean {
  return !!p && p.backupMade === false && (p.state === "keyring" || p.state === "passphrase") && contacts > 0 && !dismissed && !!actions.saveRecovery;
}

/** At start: the last recovery file's code was on screen when Beluga closed. */
export function showCodeReminder(p: Protection | null, pending: boolean, actions: ProtectionActions): boolean {
  return !!p && p.state !== "key_missing" && pending && !!actions.saveRecovery;
}

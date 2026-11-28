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

/** What the page needs from the app. Without an action the card has no button for it. */
export interface ProtectionActions {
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

/** The words and the one action of each state. */
export function cardText(p: Protection): CardText {
  const recovery = { action: "recovery" as const, label: p.backupMade ? "Save a new recovery file" : "Save a recovery file" };
  switch (p.state) {
    case "keyring":
      return { tone: "ok", title: "Protected", body: "Your messages and contacts are locked on this computer. They open by themselves when you log in.", ...recovery };
    case "passphrase":
      return { tone: "ok", title: "Protected with your passphrase", body: "Your messages and contacts are locked on this computer. Beluga needs your passphrase to open them.", ...recovery };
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
        body: "They are still on this computer, but Beluga can't find the key that opens them. This can happen after a reset or a move to a new account.",
        action: "back-in",
        label: "How to get back in",
      };
  }
}

/** The first-run line, only when the node reports it. */
export const firstRunLine = (p: Protection | null): string =>
  p && (p.state === "keyring" || p.state === "passphrase") ? "Your messages are locked on this computer." : "";

/**
 * The one reminder to save a recovery file: after the first contact, only while the node says there is none and the
 * app can save one, never again once dismissed.
 */
export function showBackupNudge(p: Protection | null, contacts: number, dismissed: boolean, actions: ProtectionActions): boolean {
  return !!p && p.backupMade === false && p.state !== "key_missing" && contacts > 0 && !dismissed && !!actions.saveRecovery;
}

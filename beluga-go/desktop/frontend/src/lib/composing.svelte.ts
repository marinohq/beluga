// What is being written, per contact: text for one person must never be sent to another, and it is still there after
// going back to the contacts.
export class Composing {
  drafts: Record<string, string> = $state({});
  /** The ID of the message being answered, or being edited. */
  replying: Record<string, string> = $state({});
  editing: Record<string, string> = $state({});
}

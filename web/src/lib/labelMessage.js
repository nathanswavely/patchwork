/**
 * The four things a message to the people who run the quilt can be about
 * (docs/adr/2026-12-02-the-label-takes-a-message.md, decision 8). Values and
 * labels are the server's; the form and the admin queue both read them here.
 */
export const LABEL_MESSAGE_TOPICS = [
  { value: 'person_or_post', label: 'A person or something posted' },
  { value: 'account', label: 'My account' },
  { value: 'broken', label: 'Something is broken' },
  { value: 'other', label: 'Something else' },
];

export function labelMessageTopic(value) {
  return LABEL_MESSAGE_TOPICS.find((t) => t.value === value)?.label || value;
}

/**
 * Whether a reply-to address is safe to put behind a mailto: link: the
 * server's own rule (looksLikeAddress in internal/handler/label_messages.go),
 * so nothing a mailto: link reads as parameters or extra recipients. The
 * queue shows anything else as plain text.
 */
export function mailtoSafe(address) {
  return typeof address === 'string' && address.length <= 254 && /^[^\s@?&%,;<>"'()\[\]]+@[^\s@?&%,;<>"'()\[\]]+$/.test(address);
}

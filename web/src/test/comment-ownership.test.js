import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

function shipped(path) {
  return readFileSync(resolve(__dirname, path), 'utf8')
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/^[ \t]*\/\/.*$/gm, '');
}

const thread = shipped('../components/CommentThread.svelte');
const commentsGo = readFileSync(resolve(__dirname, '../../../internal/handler/comments.go'), 'utf8');

// #366: Edit and Delete were gated on `comment.is_mine`, a field no comment
// payload carries, so an author never saw Edit and only an admin saw Delete.
describe('a comment knows its author (#366)', () => {
  it('reads ownership off author_id, which the server sends', () => {
    expect(commentsGo).toContain('`json:"author_id"`');
    expect(thread).toContain("import { getUser } from '../stores/auth.svelte.js';");
    expect(thread).toContain('c.author_id === viewer.id');
  });

  it('never asks for a field the payload does not carry', () => {
    expect(commentsGo).not.toContain('is_mine');
    expect(thread).not.toContain('is_mine');
  });

  it('offers the author Edit and Delete on comments and replies alike', () => {
    expect(thread).toContain('{#if isMine(comment)}');
    expect(thread).toContain('{#if isMine(comment) || isAdmin}');
    expect(thread).toContain('{#if isMine(reply)}');
    expect(thread).toContain('{#if isMine(reply) || isAdmin}');
  });
});

// #504: a reply to a reply offered reactions, Report and Block but neither
// Edit nor Delete, though the server allows both at any depth.
describe('a reply to a reply has Edit and Delete (#504)', () => {
  const open = '{#each reply.replies as nestedReply}';
  const nested = thread.slice(thread.indexOf(open), thread.indexOf('<div class="new-comment">'));
  const hidden = nested.slice(nested.indexOf('{#if nestedReply.hidden_by_block}'), nested.indexOf('{:else}'));
  const shown = nested.slice(nested.indexOf('{:else}'));

  it('offers the author Edit, and the author or an admin Delete, through the shared handlers', () => {
    expect(shown).toContain('{#if isMine(nestedReply)}');
    expect(shown).toContain('onclick={() => startEdit(nestedReply)}');
    expect(shown).toContain('{#if isMine(nestedReply) || isAdmin}');
    expect(shown).toContain('onclick={() => deleteComment(nestedReply.id)}');
    expect(shown).toContain("{deletingId === nestedReply.id ? 'Confirm delete?' : 'Delete'}");
  });

  it('edits in place and saves with PATCH like the others', () => {
    expect(shown).toContain('{#if editingId === nestedReply.id}');
    expect(shown).toContain('onclick={() => saveEdit(nestedReply.id)}');
    expect(shown.indexOf('{#if editingId === nestedReply.id}')).toBeLessThan(shown.indexOf('<MarkdownRenderer content={nestedReply.body}'));
  });

  it('draws no controls on a hidden one beyond the placeholder', () => {
    expect(hidden).toContain('<HiddenByBlock');
    expect(hidden).not.toContain('startEdit');
    expect(hidden).not.toContain('deleteComment');
  });
});

// A reply could be answered only at the top level, so in the browser a reply
// to a reply could not be written at all. Reply now sits on every level, and
// a reply to a reply joins its parent's replies, because the thread draws
// three levels and a fourth would be posted where nothing shows it.
describe('a reply can be answered', () => {
  const open = '{#each reply.replies as nestedReply}';
  const firstLevel = thread.slice(thread.indexOf('{#each comment.replies as reply'), thread.indexOf(open));
  const nested = thread.slice(thread.indexOf(open), thread.indexOf('<div class="new-comment">'));
  // The branch after `{:else}`: what a visible row draws.
  const shown = (block, v) => {
    const start = block.indexOf(`{#if ${v}.hidden_by_block}`);
    return block.slice(block.indexOf('{:else}', start));
  };
  const hidden = (block, v) => {
    const start = block.indexOf(`{#if ${v}.hidden_by_block}`);
    return block.slice(start, block.indexOf('{:else}', start));
  };

  it('has one reply form, opened under the comment pressed and posting to the parent it is given', () => {
    expect(thread.match(/placeholder="Write a reply\.\.\."/g).length).toBe(1);
    expect(thread).toContain('{#snippet replyForm(openOn, parentId)}');
    expect(thread).toContain('{#if replyingTo === openOn}');
    expect(thread).toContain('onclick={() => postReply(parentId)}');
  });

  it('offers Reply to a member on a top-level comment and a reply, each answered under itself', () => {
    expect(thread).toContain('{@render replyForm(comment.id, comment.id)}');
    expect(shown(firstLevel, 'reply')).toMatch(/\{#if isMember\}\s*<button class="action-link" onclick=\{\(\) => startReply\(reply\.id\)\}>Reply<\/button>/);
    expect(shown(firstLevel, 'reply')).toContain('{@render replyForm(reply.id, reply.id)}');
  });

  it('offers Reply on a reply to a reply, posting to its parent so it lands on a level the page draws', () => {
    expect(shown(nested, 'nestedReply')).toMatch(/\{#if isMember\}\s*<button class="action-link" onclick=\{\(\) => startReply\(nestedReply\.id\)\}>Reply<\/button>/);
    expect(shown(nested, 'nestedReply')).toContain('{@render replyForm(nestedReply.id, reply.id)}');
  });

  it('never on a hidden one', () => {
    for (const [block, v] of [[firstLevel, 'reply'], [nested, 'nestedReply']]) {
      expect(hidden(block, v)).toContain('<HiddenByBlock');
      expect(hidden(block, v)).not.toContain('startReply');
      expect(hidden(block, v)).not.toContain('replyForm');
    }
  });
});

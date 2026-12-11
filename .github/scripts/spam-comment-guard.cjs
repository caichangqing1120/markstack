const TRUSTED_AUTHORS = new Set(['OWNER', 'MEMBER', 'COLLABORATOR']);
const POWERSHELL_FETCH = /\b(?:irm|iwr|invoke-restmethod|invoke-webrequest)\b/i;
const POWERSHELL_EXEC = /\b(?:iex|invoke-expression)\s*\(\s*(?:irm|iwr|invoke-restmethod|invoke-webrequest)\b/i;
const POWERSHELL_ENCODED = /\b(?:powershell|pwsh)(?:\.exe)?\b[^\r\n]*?\s-(?:e|ec|enc|encodedcommand)\s+["']?[a-z0-9+/]{20,}={0,2}(?=["'\x60\s]|$)/i;
const KNOWN_UV_POWERSHELL = /^\s*(?:(?:powershell|pwsh)(?:\.exe)?\s+(?:-ExecutionPolicy\s+ByPass\s+)?-(?:c|Command)\s+["'])?(?:irm|iwr|invoke-restmethod|invoke-webrequest)\s+https:\/\/astral\.sh\/uv\/install\.ps1\s*\|\s*(?:iex|invoke-expression)["']?\x60?\s*$/i;
const KNOWN_INSTALL_SCRIPT = /^https:\/\/(?:astral\.sh\/uv\/install\.sh|raw\.githubusercontent\.com\/Homebrew\/install\/HEAD\/install\.sh)$/;
function knownInstaller(stage, shell) {
  // Only flag-only options and one exact URL qualify; curl also accepts schemeless URLs.
  const command = stage.match(/^\s*\x60?(?:\$\s+)?(?:curl|wget)(?:\s+-[a-zA-Z]+)*\s+(https:\/\/[^\s'"\x60)]+)\s*$/i);
  return command && KNOWN_INSTALL_SCRIPT.test(command[1]) && /^\s*(?:bash|zsh|dash|ksh|sh)\s*\x60?\s*$/i.test(shell);
}
const REMOTE_FETCH = /^\s*[\x60]?(?:\$\s+)?(?:curl|wget)\s+[^\r\n]*https?:\/\/\S+/i;
const SHELL = /^\s*(?:sudo\s+)?(?:bash|zsh|dash|ksh|sh)(?=[\x60\s]|$)/i;

function suspiciousReason(comment) {
  if (comment.user?.type === 'Bot' || TRUSTED_AUTHORS.has(comment.author_association)) return;
  // shortcut: Scan literal command patterns without interpreting scripts, expand when a new spam pattern is confirmed.
  const text = (comment.body ?? '').normalize('NFKC').replace(/\p{Cf}|\x60(?=[a-z])/giu, '');
  for (const line of text.split(/\r?\n/)) {
    // Blockquotes can contain evidence that a reporter is asking maintainers to remove.
    if (/^\s*>/.test(line) || KNOWN_UV_POWERSHELL.test(line)) continue;
    if (POWERSHELL_EXEC.test(line)) return 'powershell-download-and-execute';
    if (POWERSHELL_ENCODED.test(line)) return 'powershell-encoded-command';
    const stages = line.split('|');
    for (let i = 1; i < stages.length; i++) {
      if (POWERSHELL_FETCH.test(stages[i - 1]) && /^\s*(?:iex|invoke-expression)\b/i.test(stages[i])) {
        return 'powershell-download-and-execute';
      }
      if (REMOTE_FETCH.test(stages[i - 1]) && SHELL.test(stages[i]) && !knownInstaller(stages[i - 1], stages[i])) return 'remote-script-pipe';
    }
  }
}

async function guardComment({ github, context }) {
  const { action, comment } = context.payload;
  if (context.eventName !== 'issue_comment' || (action !== 'created' && action !== 'edited')) return;
  if (!Number.isSafeInteger(comment?.id) || comment.id <= 0 || !suspiciousReason(comment)) return;

  const args = { ...context.repo, comment_id: comment.id };
  try {
    // A queued event may describe content that has already been edited or removed.
    const { data: current } = await github.rest.issues.getComment(args);
    const reason = suspiciousReason(current);
    if (!reason) return;
    await github.rest.issues.deleteComment(args);
    return reason;
  } catch (error) {
    if (error.status !== 404) throw error;
  }
}

module.exports = { guardComment };

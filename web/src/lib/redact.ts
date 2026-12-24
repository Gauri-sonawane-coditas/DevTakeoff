/**
 * Removes secret values from config files in the browser, before anything is
 * sent to the team server. Mirrors internal/redact (Go), which does the same
 * again on the server as a second line of defence. Keep the two in step.
 *
 * Only the value of a secret-looking key is blanked; the key stays. References
 * such as ${DB_PASSWORD} are kept, and URL passwords are removed everywhere.
 */
export type ConfigFormat = 'dotenv' | 'yaml' | 'json' | 'toml';

const SECRET_NAME = /(secret|password|passwd|pwd|token|api[_-]?key|private|credential|auth)/i;
const URL_PASSWORD = /([A-Za-z][A-Za-z0-9+.\-]*:\/\/[^:/@\s]*:)[^@\s/]+@/g;
const REFERENCE = /^["']?\$(\{[A-Za-z_][A-Za-z0-9_]*(:?[-=?+][^}]*)?\}|[A-Za-z_][A-Za-z0-9_]*)["']?$/;

const DOTENV_LINE = /^(\s*(?:export\s+)?)([A-Za-z_][A-Za-z0-9_.-]*)(\s*=\s*)(.*)$/;
const YAML_LINE = /^(\s*(?:-\s+)?)("?'?[A-Za-z_][A-Za-z0-9_.-]*"?'?)(\s*:\s*)(.+)$/;
const TOML_LINE = /^(\s*)("?[A-Za-z_][A-Za-z0-9_.-]*"?)(\s*=\s*)(.+)$/;
const JSON_LINE = /^(\s*"([^"]+)"\s*:\s*)(.+?)(,?)\s*$/;

export function stripUrlPasswords(s: string): string {
  return s.includes('://') && s.includes('@') ? s.replace(URL_PASSWORD, '$1@') : s;
}

const indentOf = (s: string) => s.length - s.trimStart().length;

function stripComment(v: string): string {
  let quote = '';
  for (let i = 0; i < v.length; i++) {
    const c = v[i];
    if (quote) {
      if (c === quote) quote = '';
    } else if (c === '"' || c === "'") {
      quote = c;
    } else if (c === '#' && i > 0 && (v[i - 1] === ' ' || v[i - 1] === '\t')) {
      return v.slice(0, i).trim();
    }
  }
  return v;
}

/** Is there a real value (not empty, not a reference to another variable)? */
function hasLiteral(value: string): boolean {
  const v = value.trim();
  if (v === '' || v === '""' || v === "''" || v === 'null' || v === '~' || v.startsWith('#')) return false;
  return !REFERENCE.test(stripComment(v));
}

export interface Redacted {
  text: string;
  /** How many secret values were blanked. */
  removed: number;
}

export function redactConfig(format: ConfigFormat, content: string): Redacted {
  const lines = content.split('\n');
  let removed = 0;
  let skipBelow = -1; // YAML block scalar of a secret key: drop the lines indented deeper than this
  for (let i = 0; i < lines.length; i++) {
    const raw = lines[i].replace(/\r$/, '');
    const cr = lines[i].slice(raw.length);
    if (skipBelow >= 0) {
      if (raw.trim() === '' || indentOf(raw) > skipBelow) {
        lines[i] = '';
        continue;
      }
      skipBelow = -1;
    }
    const t = raw.trim();
    if (t === '' || t.startsWith('#')) continue;
    let out = raw;
    if (format === 'json') {
      const m = JSON_LINE.exec(raw);
      if (m) {
        const [, head, name, value, comma] = m;
        if (SECRET_NAME.test(name) && hasLiteral(value) && !value.startsWith('{') && !value.startsWith('[')) {
          out = `${head}""${comma}`;
          removed++;
        } else {
          out = head + stripUrlPasswords(value) + comma;
        }
      } else {
        out = stripUrlPasswords(raw);
      }
    } else {
      const re = format === 'dotenv' ? DOTENV_LINE : format === 'yaml' ? YAML_LINE : TOML_LINE;
      const m = re.exec(raw);
      if (!m) {
        out = stripUrlPasswords(raw);
      } else {
        const [, prefix, key, sep, value] = m;
        const name = key.replace(/^["']+|["']+$/g, '');
        if (SECRET_NAME.test(name) && hasLiteral(value)) {
          removed++;
          const v = value.trim();
          if (format === 'yaml' && (v.startsWith('|') || v.startsWith('>'))) {
            out = prefix + key + sep + v[0];
            skipBelow = indentOf(raw);
          } else {
            out = prefix + key + sep + (format === 'dotenv' ? '' : '""');
          }
        } else {
          out = prefix + key + sep + stripUrlPasswords(value);
        }
      }
    }
    lines[i] = out + cr;
  }
  return { text: lines.join('\n'), removed };
}

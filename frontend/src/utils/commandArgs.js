// Parse argument grouping only. No shell, substitution, redirection or globbing.
// Backslashes in Windows paths (including UNC) remain literal unless escaping
// a quote or (outside quotes) whitespace. Single-quoted content is entirely literal.
export function parseCommandArgs(input) {
  const args = [];
  let value = '', quote = '', started = false;
  const text = String(input ?? '');
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quote === "'") {
      if (c === "'") quote = ''; else value += c;
      started = true;
      continue;
    }
    if (c === '\\') {
      const next = text[i + 1];
      if (next && (next === '"' || (!quote && (next === "'" || /\s/.test(next))))) {
        value += next; i++;
      } else value += c;
      started = true;
    } else if (quote === '"') {
      if (c === '"') quote = ''; else value += c;
    } else if (c === '"' || c === "'") {
      quote = c; started = true;
    } else if (/\s/.test(c)) {
      if (started) args.push(value);
      value = ''; started = false;
    } else {
      value += c; started = true;
    }
  }
  if (quote) throw new Error('Unclosed quote in command');
  if (started) args.push(value);
  return args;
}

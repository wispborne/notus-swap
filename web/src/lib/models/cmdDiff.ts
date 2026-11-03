// Compares two llama-server commands flag by flag, for the Models page.

const isFlag = (a: string) => /^-{1,2}[A-Za-z]/.test(a)

/**
 * Reads a command's arguments as flags and their values. A flag takes the
 * next argument as its value unless that is another flag. Arguments that
 * aren't flags or values (the program, for one) are keyed by position.
 * A flag given more than once is keyed with its count, such as "-ot (2)".
 */
function flags(args: string[]): Map<string, string> {
  const out = new Map<string, string>()
  const seen = new Map<string, number>()
  let pos = 0
  for (let i = 0; i < args.length; i++) {
    const a = args[i]
    if (!isFlag(a)) {
      out.set(`#${pos++}`, a)
      continue
    }
    let name = a
    let value = ''
    const eq = a.indexOf('=')
    if (a.startsWith('--') && eq > 0) {
      name = a.slice(0, eq)
      value = a.slice(eq + 1)
    } else if (i + 1 < args.length && !isFlag(args[i + 1])) {
      value = args[++i]
    }
    const n = (seen.get(name) ?? 0) + 1
    seen.set(name, n)
    out.set(n > 1 ? `${name} (${n})` : name, value)
  }
  return out
}

// Strata's engine settings, which notus-swap adds to a Strata model's
// command as --strata.<name>=<value> (llamaswap.Strata.SettingArgs).
const strata = (args: string[]) => args.some((a) => a.startsWith('--strata.'))

/** One difference between two commands. `flag` is '' for an argument that isn't a flag, such as the program. */
export type Change =
  | { kind: 'note'; text: string }
  | { kind: 'added' | 'removed'; flag: string; value: string }
  | { kind: 'changed'; flag: string; from: string; to: string }

const flagOf = (key: string) => (key.startsWith('#') ? '' : key)

/** What changed from `before` to `after`, flag by flag. */
export function cmdDiff(before: string[], after: string[]): Change[] {
  // Commands stored before notus-swap read Strata's settings have none of
  // them. That isn't a change of settings, so the first record is one note.
  const recorded = strata(after) && !strata(before)
  if (recorded) after = after.filter((x) => !x.startsWith('--strata.'))
  const a = flags(before)
  const b = flags(after)
  const out: Change[] = recorded ? [{ kind: 'note', text: 'Strata engine settings recorded' }] : []
  for (const [k, v] of b) {
    const old = a.get(k)
    if (old === undefined) out.push({ kind: 'added', flag: flagOf(k), value: v })
    else if (old !== v) out.push({ kind: 'changed', flag: flagOf(k), from: old, to: v })
  }
  for (const [k, v] of a) if (!b.has(k)) out.push({ kind: 'removed', flag: flagOf(k), value: v })
  return out
}

/**
 * Two paths with the folders they share at the start and end replaced by
 * "…", so only the part that changed is left: "C:/a/launch/x-128k.json" and
 * "C:/a/launch/x-262k.json" become "…/x-128k.json" and "…/x-262k.json".
 * Values that aren't both paths come back as they are.
 */
export function shortPaths(from: string, to: string): [string, string] {
  const x = from.split(/[/\\]/)
  const y = to.split(/[/\\]/)
  if (x.length < 2 || y.length < 2) return [from, to]
  let start = 0
  while (start < x.length - 1 && start < y.length - 1 && x[start] === y[start]) start++
  let end = 0
  while (end < x.length - start - 1 && end < y.length - start - 1 && x.at(-1 - end) === y.at(-1 - end)) end++
  if (!start && !end) return [from, to]
  const cut = (p: string[]) => (start ? '…/' : '') + p.slice(start, p.length - end).join('/') + (end ? '/…' : '')
  return [cut(x), cut(y)]
}

/** Whole numbers of four or more digits get commas, as elsewhere on the page: "13841" → "13,841". */
export const showValue = (v: string) => (/^\d{4,}$/.test(v) ? Number(v).toLocaleString('en-US') : v)

/** Joins arguments back into one line, quoting any that hold spaces. */
export function cmdLine(args: string[]) {
  return args.map((a) => (/[\s"']/.test(a) ? `'${a.replaceAll("'", `'\\''`)}'` : a)).join(' ')
}

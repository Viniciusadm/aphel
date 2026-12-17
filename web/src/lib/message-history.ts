export function splitHistory(text: string, historyLine?: number | null): { reply: string; history: string | null } {
  const lines = text.split('\n')
  const start = historyLine ?? 0
  if (start <= 0 || start >= lines.length) return { reply: text, history: null }
  return {
    reply: lines.slice(0, start).join('\n').trimEnd(),
    history: lines
      .slice(start)
      .map((line) => line.replace(/^\s*>\s?/, ''))
      .join('\n')
      .trim(),
  }
}

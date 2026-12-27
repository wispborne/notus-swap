/**
 * Runs `fn` now and then every `ms`, but not while the tab is hidden: nobody
 * is looking, and the answers cost the server CPU time. When the tab is shown
 * again, it runs at once. Returns a function that stops it.
 */
export function pollVisible(fn: () => void, ms: number): () => void {
  let timer: ReturnType<typeof setInterval> | undefined
  const start = () => {
    clearInterval(timer)
    timer = undefined
    if (document.hidden) return
    fn()
    timer = setInterval(fn, ms)
  }
  start()
  document.addEventListener('visibilitychange', start)
  return () => {
    clearInterval(timer)
    document.removeEventListener('visibilitychange', start)
  }
}

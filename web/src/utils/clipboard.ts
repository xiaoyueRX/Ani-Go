export async function copyToClipboard(text: string): Promise<boolean> {
  if (!text) return false
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // fallback to execCommand below
  }
  if (typeof document === 'undefined') return false
  const input = document.createElement('textarea')
  input.value = text
  input.setAttribute?.('readonly', '')
  if (input.style) {
    input.style.position = 'fixed'
    input.style.opacity = '0'
  }
  try {
    document.body.appendChild(input)
    input.select()
    return Boolean(document.execCommand?.('copy'))
  } catch {
    return false
  } finally {
    input.remove()
  }
}

/** How the key is called that belongs to commands. */
export const command = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘' : 'Ctrl'
export const searchKeys = `${command} K`

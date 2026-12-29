import { createStore } from './store'

const key = 'taskpro-single-keys'
const isOff = (kept: string | null) => kept === 'off'

function read() {
  try {
    return !isOff(localStorage.getItem(key))
  } catch {
    return true
  }
}

/**
 * Whether single letters such as C do something. Speech control may type letters by accident, so everybody can switch them
 * off (WCAG 2.1.4). Only this browser knows it, because it belongs to how somebody uses this computer.
 */
export const singleKeys = createStore(read())

export function switchSingleKeys(isOn: boolean) {
  singleKeys.set(() => isOn)
  try {
    localStorage.setItem(key, isOn ? 'on' : 'off')
  } catch {
    // It holds until the page is closed.
  }
}

addEventListener('storage', e => {
  if (e.key === key) singleKeys.set(() => !isOff(e.newValue))
})

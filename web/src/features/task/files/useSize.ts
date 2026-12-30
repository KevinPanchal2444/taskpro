import { useIntl } from 'react-intl'

const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte'] as const

/** Bytes for people: "12 bytes", "340 kB", "2.4 MB". */
export function useSize() {
  const { formatNumber } = useIntl()
  return (bytes: number) => {
    const step = Math.min(units.length - 1, Math.max(0, Math.floor(Math.log10(Math.max(1, bytes)) / 3)))
    return formatNumber(bytes / 1000 ** step, { style: 'unit', unit: units[step], unitDisplay: step ? 'short' : 'long', maximumFractionDigits: step > 1 ? 1 : 0 })
  }
}

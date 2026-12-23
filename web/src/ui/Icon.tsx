const files = import.meta.glob<string>('../../../design/icons/*.svg', { query: '?raw', import: 'default', eager: true })
const paths = new Map(Object.entries(files).map(([file, svg]) => [file.slice(file.lastIndexOf('/') + 1, -4), / d="([^"]+)"/.exec(svg)?.[1]]))

/** A symbol of the Phosphor set. It says nothing to screen readers, so there is always a word or a name beside it. */
export function Icon({ name, className = '' }: { name: string; className?: string }) {
  return (
    <svg className={`icon ${className}`} viewBox="0 0 256 256" aria-hidden="true">
      <path d={paths.get(name)} />
    </svg>
  )
}

import type { Mark } from '../../api/gen/types'

/** A text with the found words in highlighter. */
export const Marked = ({ text, marks }: { text: string; marks: Mark[] }) => (
  <>
    {marks.map(({ start, end }, at) => [
      text.slice(marks[at - 1]?.end ?? 0, start),
      <mark key={start} className="rounded-[3px] bg-marker text-on-marker">
        {text.slice(start, end)}
      </mark>,
    ])}
    {text.slice(marks.at(-1)?.end ?? 0)}
  </>
)

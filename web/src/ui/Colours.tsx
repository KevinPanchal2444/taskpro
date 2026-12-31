import type { ComponentProps, ReactNode } from 'react'
import { useIntl } from 'react-intl'
import { SwatchLabel } from './small'
import type { Swatch } from './StatusBox'

const colours: Swatch[] = ['gray', 'blue', 'cyan', 'green', 'amber', 'red', 'pink', 'violet']

/** One of the eight colours. What `register` returns goes to each of them. */
export function Colours({ label, ...rest }: { label: ReactNode } & ComponentProps<'input'>) {
  const { formatMessage } = useIntl()
  return (
    <fieldset className="mt-4 min-w-0 border-0 p-0">
      <legend className="pb-[0.375rem] font-[500]">{label}</legend>
      <div className="grid grid-cols-[repeat(auto-fill,minmax(7rem,1fr))]">
        {colours.map(c => (
          <label key={c} className="flex min-h-[2.25rem] items-center gap-2">
            <input type="radio" value={c} {...rest} />
            <SwatchLabel name={formatMessage({ id: `colour.${c}` })} colour={c} />
          </label>
        ))}
      </div>
    </fieldset>
  )
}

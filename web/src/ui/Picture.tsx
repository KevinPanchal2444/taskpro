import { useEffect, useRef, type ComponentProps } from 'react'

const waits = [1, 2, 4, 8] // seconds

/**
 * Shows a small picture. The server makes it a moment after the upload and tells nobody, so it is asked for a few times. If
 * it never comes, the browser shows the `alt`.
 */
export function showPicture(image: HTMLImageElement, address: string) {
  let tried = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  const again = () => {
    const wait = waits[tried++]
    if (wait || !image.alt) image.removeAttribute('src') // instead of the browser's sign for a broken picture
    if (wait) timer = setTimeout(() => (image.src = `${address}?again=${tried}`), wait * 1000)
  }
  image.addEventListener('error', again)
  image.src = address
  return () => {
    clearTimeout(timer)
    image.removeEventListener('error', again)
  }
}

export function Picture({ address, alt, ...rest }: { address: string; alt: string } & Omit<ComponentProps<'img'>, 'src'>) {
  const image = useRef<HTMLImageElement>(null)
  useEffect(() => showPicture(image.current!, address), [address])
  return <img ref={image} alt={alt} decoding="async" loading="lazy" draggable={false} {...rest} />
}

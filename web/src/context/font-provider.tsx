import { createContext, useContext, useEffect, useState } from 'react'
import { fonts } from '@/config/fonts'
import { getCookie, setCookie } from '@/lib/cookies'

type Font = keyof typeof fonts

const FONT_COOKIE_NAME = 'font'
const FONT_COOKIE_MAX_AGE = 60 * 60 * 24 * 365 // 1 year
const fontClasses = Object.values(fonts).map(({ className }) => className)

type FontContextType = {
  font: Font
  setFont: (font: Font) => void
}

const FontContext = createContext<FontContextType | null>(null)

export function FontProvider({ children }: { children: React.ReactNode }) {
  const [font, setFontState] = useState<Font>(() => {
    const savedFont = getCookie(FONT_COOKIE_NAME)
    return savedFont && Object.hasOwn(fonts, savedFont)
      ? (savedFont as Font)
      : 'inter'
  })

  useEffect(() => {
    const { classList } = document.documentElement
    classList.remove(...fontClasses)
    classList.add(fonts[font].className)
  }, [font])

  const setFont = (font: Font) => {
    setCookie(FONT_COOKIE_NAME, font, FONT_COOKIE_MAX_AGE)
    setFontState(font)
  }

  return <FontContext value={{ font, setFont }}>{children}</FontContext>
}

// eslint-disable-next-line react-refresh/only-export-components
export const useFont = () => {
  const context = useContext(FontContext)
  if (!context) {
    throw new Error('useFont must be used within a FontProvider')
  }
  return context
}

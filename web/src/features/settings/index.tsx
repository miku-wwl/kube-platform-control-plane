import { useState } from 'react'
import {
  Root as RadioGroup,
  Item as RadioItem,
} from '@radix-ui/react-radio-group'
import { fonts } from '@/config/fonts'
import { Info, Languages, Monitor } from 'lucide-react'
import { IconThemeDark } from '@/assets/custom/icon-theme-dark'
import { IconThemeLight } from '@/assets/custom/icon-theme-light'
import { IconThemeSystem } from '@/assets/custom/icon-theme-system'
import { release } from '@/domain/release'
import { useFont } from '@/context/font-provider'
import { useI18n } from '@/context/language'
import { useTheme } from '@/context/theme-provider'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Separator } from '@/components/ui/separator'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Code, Facts, Page } from '@/components/console'

type Section = 'appearance' | 'language' | 'about'
const themeChoices = [
  { value: 'light', label: 'Light', Icon: IconThemeLight },
  { value: 'dark', label: 'Dark', Icon: IconThemeDark },
  { value: 'system', label: 'System', Icon: IconThemeSystem },
] as const

export function Settings({
  section,
  onSection,
}: {
  section: Section
  onSection: (section: Section) => void
}) {
  const { t, language, setLanguage } = useI18n()
  const { theme, resolvedTheme, setTheme } = useTheme()
  const { font, setFont } = useFont()
  const [selectedTheme, setSelectedTheme] = useState<typeof theme>()
  const [selectedFont, setSelectedFont] = useState<typeof font>()
  return (
    <Page
      title={t('Settings')}
      description={t(
        'Manage your console preferences and review the release configuration.'
      )}
      titleClassName='md:text-3xl'
    >
      <Separator className='mb-6' />
      <Tabs
        value={section}
        onValueChange={(value) => onSection(value as Section)}
        className='items-start gap-6 lg:flex-row lg:gap-12'
      >
        <TabsList className='h-auto flex-wrap justify-start gap-1 bg-transparent p-0 lg:w-38 lg:shrink-0 lg:flex-col lg:items-stretch'>
          <TabsTrigger
            className='h-9 justify-start data-[state=active]:bg-muted data-[state=active]:shadow-none'
            value='appearance'
          >
            <Monitor />
            {t('Appearance')}
          </TabsTrigger>
          <TabsTrigger
            className='h-9 justify-start data-[state=active]:bg-muted data-[state=active]:shadow-none'
            value='language'
          >
            <Languages />
            {t('Language')}
          </TabsTrigger>
          <TabsTrigger
            className='h-9 justify-start data-[state=active]:bg-muted data-[state=active]:shadow-none'
            value='about'
          >
            <Info />
            {t('Console information')}
          </TabsTrigger>
        </TabsList>
        <TabsContent
          value='appearance'
          className='w-full max-w-2xl min-w-0 space-y-4'
        >
          <div>
            <h2 className='text-lg font-medium'>{t('Appearance')}</h2>
            <p className='text-sm text-muted-foreground'>
              {t('Choose how the Console looks on this device.')}
            </p>
          </div>
          <Separator />
          <form
            className='space-y-6'
            onSubmit={(event) => {
              event.preventDefault()
              if (selectedTheme) setTheme(selectedTheme)
              if (selectedFont) setFont(selectedFont)
              setSelectedTheme(undefined)
              setSelectedFont(undefined)
            }}
          >
            <div className='space-y-2'>
              <Label htmlFor='console-font'>{t('Font')}</Label>
              <Select
                value={selectedFont ?? font}
                onValueChange={(value) => setSelectedFont(value as typeof font)}
              >
                <SelectTrigger className='w-48' id='console-font'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {fonts.map((value) => (
                    <SelectItem key={value} value={value}>
                      {value === 'inter' ? 'Inter' : 'Manrope'}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className='text-sm text-muted-foreground'>
                {t('Set the font used by the Console.')}
              </p>
            </div>
            <fieldset className='space-y-2'>
              <legend className='text-sm font-medium'>{t('Theme')}</legend>
              <p className='text-sm text-muted-foreground'>
                {t('Current appearance')}{' '}
                {t(resolvedTheme === 'dark' ? 'Dark' : 'Light')}
              </p>
              <RadioGroup
                value={selectedTheme ?? theme}
                onValueChange={(value) =>
                  setSelectedTheme(value as typeof theme)
                }
                className='grid max-w-xl grid-cols-3 gap-3 sm:gap-5'
                aria-label={t('Theme')}
              >
                {themeChoices.map(({ value, label, Icon }) => (
                  <RadioItem
                    key={value}
                    value={value}
                    className='group min-w-0 rounded-lg border-2 border-muted p-1 text-start focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none data-[state=checked]:border-primary'
                  >
                    <Icon className='w-full' aria-hidden='true' />
                    <span className='block px-2 py-1 text-sm font-medium'>
                      {t(label)}
                    </span>
                  </RadioItem>
                ))}
              </RadioGroup>
            </fieldset>
            <Button type='submit'>{t('Update preferences')}</Button>
          </form>
        </TabsContent>
        <TabsContent
          value='language'
          className='w-full max-w-2xl min-w-0 space-y-4'
        >
          <div>
            <h2 className='text-lg font-medium'>{t('Language')}</h2>
            <p className='text-sm text-muted-foreground'>
              {t('Select the console display language.')}
            </p>
          </div>
          <Separator />
          <Label htmlFor='console-language'>{t('Display language')}</Label>
          <Select
            value={language}
            onValueChange={(value) => setLanguage(value as 'en' | 'zh')}
          >
            <SelectTrigger id='console-language' className='w-48'>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value='en'>English</SelectItem>
              <SelectItem value='zh'>简体中文</SelectItem>
            </SelectContent>
          </Select>
        </TabsContent>
        <TabsContent
          value='about'
          className='w-full max-w-2xl min-w-0 space-y-4'
        >
          <h2 className='text-lg font-medium'>{t('Console information')}</h2>
          <Separator />
          <Facts
            values={[
              [t('Release'), release.version],
              [t('Terraform'), release.runnerTerraformVersion],
              [t('AWS provider'), release.runnerAWSProviderVersion],
              [t('Source revision'), <Code>{release.sourceRevision}</Code>],
              [t('Runner image'), <Code>{release.images.runner}</Code>],
              [t('Controller image'), <Code>{release.images.controller}</Code>],
              [t('Halter image'), <Code>{release.images.halter}</Code>],
            ]}
          />
        </TabsContent>
      </Tabs>
    </Page>
  )
}

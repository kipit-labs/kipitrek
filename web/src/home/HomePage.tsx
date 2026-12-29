import { useMemo, type ReactNode } from 'react'
import { I18nextProvider, useTranslation } from 'react-i18next'

import { Critter } from '@kipit-labs/kipitidy/critter'
import i18n, { type Language } from '@/i18n'
import { languageOptions } from '@/i18n/languages'
import { LogoMark } from '@/features/layout/Logo'

import { useFormat } from './format'
import { ProfilePanel } from './ProfilePanel'
import { ascent, contours, featured, movingHours, others, samples, summit, summitPt, toPath, totalKm } from './terrain'

// Same palette as the app's map (features/hikes/colors.ts).
const trackColors = ['#2e86ab', '#8cb369', '#9c6ade', '#f4a259']

const MAP_W = 1600
const MAP_H = 1000

/** The landing page in lang, prerendered once per language. */
export function HomePage({ lang }: { lang: Language }) {
  const instance = useMemo(() => i18n.cloneInstance({ lng: lang, initAsync: false }), [lang])
  return (
    <I18nextProvider i18n={instance}>
      <Page />
    </I18nextProvider>
  )
}

function Page() {
  return (
    <div className="bg-paper text-ink font-sans antialiased">
      <Header />
      <main>
        <Hero />
        <HikeDetail />
        <Season />
        <Together />
        <Details />
        <Closing />
      </main>
      <Footer />
    </div>
  )
}

function Header() {
  const { t, i18n } = useTranslation()
  return (
    <header className="relative z-20 mx-auto flex max-w-7xl items-center justify-between gap-4 px-4 py-4 sm:px-8">
      <a href="/" className="flex items-center gap-2 rounded-md font-display text-lg font-bold tracking-tight">
        <LogoMark className="size-6" />
        kipitrek
      </a>
      <nav className="flex items-center gap-1 text-sm font-medium" aria-label={t('home.account')}>
        {/* Plain links: the server remembers the choice and serves the page in that language. */}
        <span className="mr-1 flex items-center">
          {languageOptions.map(({ value, label, flag: Flag }) => (
            <a
              key={value}
              href={`/?lang=${value}`}
              hrefLang={value}
              lang={value}
              aria-label={label}
              title={label}
              aria-current={i18n.language === value ? 'true' : undefined}
              className="hover:bg-ink/5 aria-[current]:bg-ink/10 grid h-9 w-10 place-items-center rounded-full"
            >
              <Flag className="h-3 w-4.5 rounded-[2px] shadow-[0_0_0_0.5px_rgb(0_0_0/0.25)]" />
            </a>
          ))}
        </span>
        <a href="/login" className="hover:bg-ink/5 rounded-full px-3 py-2">
          {t('common.signIn')}
        </a>
        <a href="/register" className="bg-trail hover:bg-trail/90 rounded-full px-4 py-2 text-white">
          {t('common.createAccount')}
        </a>
      </nav>
    </header>
  )
}

function Hero() {
  const { t } = useTranslation()
  return (
    <section className="relative -mt-[68px] overflow-hidden md:min-h-[min(820px,100svh)]">
      <div className="relative z-10 mx-auto flex max-w-7xl flex-col px-4 pt-28 sm:px-8 md:min-h-[min(820px,100svh)] md:justify-center md:pt-24 md:pb-40">
        <h1 className="font-display max-w-[11ch] text-[clamp(2.75rem,7.5vw,6.25rem)] leading-[0.92] font-bold tracking-[-0.035em] text-balance">
          {t('home.hero.title')}
        </h1>
        <p className="text-ink-soft mt-6 max-w-[34rem] text-lg leading-relaxed text-pretty">
          {t('home.hero.text')}
        </p>
        <div className="mt-8 flex flex-wrap items-center gap-3">
          <a href="/register" className="bg-trail hover:bg-trail/90 rounded-full px-6 py-3 font-semibold text-white">
            {t('home.createAnAccount')}
          </a>
          <a href="/login" className="hover:bg-ink/5 rounded-full px-5 py-3 font-medium">
            {t('common.signIn')}
          </a>
        </div>
      </div>

      <div className="relative mt-10 aspect-square sm:aspect-[4/3] md:absolute md:inset-0 md:mt-0 md:aspect-auto">
        <TopoMap />
        {/* Keeps the headline legible where it overlaps the map. */}
        <div className="from-paper via-paper/80 pointer-events-none absolute inset-0 hidden bg-gradient-to-r via-30% to-transparent to-55% md:block" />
        <div className="from-paper pointer-events-none absolute inset-x-0 top-0 h-16 bg-gradient-to-b to-transparent md:h-32" />
        <HikeLabel />
      </div>
    </section>
  )
}

const contourPaths = contours(MAP_W, MAP_H, 110, 70, 24)

function TopoMap() {
  const { t } = useTranslation()
  const f = useFormat()
  const d = toPath(featured, MAP_W, MAP_H)
  const sx = summitPt[0] * MAP_W
  const sy = summitPt[1] * MAP_H
  return (
    <svg
      viewBox={`0 0 ${MAP_W} ${MAP_H}`}
      preserveAspectRatio="xMaxYMid slice"
      className="absolute inset-0 size-full"
      role="img"
      aria-label={t('home.mapAlt')}
    >
      <g fill="none" stroke="var(--contour)" strokeLinecap="round" strokeLinejoin="round">
        {contourPaths.map((c, k) => (
          <path key={k} d={c.d} strokeWidth={c.index ? 1.8 : 0.9} opacity={c.index ? 0.9 : 0.55} />
        ))}
      </g>
      <g fill="none" strokeLinecap="round" strokeLinejoin="round">
        {others.map((t, k) => (
          <path key={k} d={toPath(t, MAP_W, MAP_H)} stroke={trackColors[k]} strokeWidth={4} opacity={0.85} />
        ))}
        <path d={d} stroke="var(--paper)" strokeWidth={11} />
        <path className="draw-track" d={d} pathLength={1} stroke="var(--trail)" strokeWidth={6} />
      </g>
      <g className="summit-label" transform={`translate(${sx} ${sy})`}>
        <path d="M0 -9 L8 5 L-8 5 Z" fill="var(--ink)" />
        <text x={14} y={5} className="font-display" fontSize={22} fontWeight={700} fill="var(--ink)">
          {f.whole(summit.ele)}
        </text>
      </g>
    </svg>
  )
}

function HikeLabel() {
  const { t } = useTranslation()
  const f = useFormat()
  return (
    <div className="summit-label bg-paper/90 absolute right-4 bottom-4 rounded-2xl px-4 py-3 shadow-[0_1px_0_var(--line),0_12px_32px_-12px_rgb(28_42_34/0.35)] backdrop-blur sm:right-8 sm:bottom-8">
      <div className="flex items-center gap-2 text-sm font-semibold">
        <span className="bg-trail size-2.5 rounded-full" aria-hidden />
        Pointe de la Combe
      </div>
      <dl className="mt-2 grid grid-cols-3 gap-x-5 text-sm">
        <Stat label={t('home.distance')} value={f.km(totalKm)} />
        <Stat label={t('home.ascent')} value={f.m(ascent(samples))} />
        <Stat label={t('home.moving')} value={f.duration(movingHours)} />
      </dl>
    </div>
  )
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-ink-soft text-xs">{label}</dt>
      <dd className="font-medium tabular-nums">{value}</dd>
    </div>
  )
}

function Section({ title, children, aside, flip }: { title: string; children: ReactNode; aside: ReactNode; flip?: boolean }) {
  return (
    <section className="mx-auto grid max-w-7xl items-center gap-10 px-4 py-16 sm:px-8 md:grid-cols-12 md:gap-12 md:py-20">
      <div className={flip ? 'md:order-2 md:col-span-5 md:col-start-8' : 'md:col-span-5'}>
        <h2 className="font-display text-[clamp(2rem,4vw,3.25rem)] leading-[1] font-bold tracking-[-0.03em] text-balance">
          {title}
        </h2>
        <div className="text-ink-soft mt-5 space-y-4 text-lg leading-relaxed text-pretty">{children}</div>
      </div>
      <div className={flip ? 'md:order-1 md:col-span-7' : 'md:col-span-6 md:col-start-7'}>{aside}</div>
    </section>
  )
}

function HikeDetail() {
  const { t } = useTranslation()
  return (
    <Section
      title={t('home.detail.title')}
      aside={<ProfilePanel />}
    >
      <p>{t('home.detail.charts')}</p>
      <p>{t('home.detail.replay')}</p>
    </Section>
  )
}

// A made-up month that starts on a Tuesday; days map to hike colors.
const month = { index: 5, offset: 1, days: 30 }
const hikeDays: Record<number, string[]> = {
  1: ['#2e86ab'],
  6: ['#e4572e'],
  7: ['#8cb369'],
  13: ['#e4572e', '#9c6ade'],
  14: ['#f4a259'],
  20: ['#2e86ab'],
  21: ['#e4572e'],
  24: ['#8cb369'],
  27: ['#9c6ade', '#2e86ab'],
  28: ['#e4572e'],
}

function Season() {
  const { t, i18n } = useTranslation()
  const monthName = new Intl.DateTimeFormat(i18n.language, { month: 'long' }).format(new Date(2024, month.index, 1))
  // 2024-01-01 is a Monday.
  const weekdays = Array.from({ length: 7 }, (_, k) =>
    new Intl.DateTimeFormat(i18n.language, { weekday: 'short' }).format(new Date(2024, 0, 1 + k)),
  )
  const cells = [...Array(month.offset).fill(null), ...Array.from({ length: month.days }, (_, k) => k + 1)]
  return (
    <Section title={t('home.season.title')} flip aside={
      <figure className="border-line rounded-[28px] border p-5 sm:p-7">
        <figcaption className="font-display flex items-baseline justify-between text-2xl font-bold tracking-tight">
          <span className="capitalize">{monthName}</span>
          <span className="text-ink-soft font-sans text-sm font-medium">{t('home.season.summary')}</span>
        </figcaption>
        <div className="text-ink-soft mt-5 grid grid-cols-7 gap-1.5 text-center text-xs font-medium" aria-hidden>
          {weekdays.map((d) => (
            <div key={d}>{d}</div>
          ))}
        </div>
        <ol className="mt-2 grid grid-cols-7 gap-1.5">
          {cells.map((day, k) => (
            <li
              key={k}
              className={`flex aspect-square flex-col justify-between rounded-xl p-1.5 text-xs tabular-nums sm:p-2 sm:text-sm ${day ? (hikeDays[day] ? 'bg-paper-2 font-semibold' : 'text-ink-soft') : ''}`}
            >
              {day}
              {day && hikeDays[day] && (
                <span className="flex gap-1">
                  {hikeDays[day].map((c, i) => (
                    <span key={i} className="h-1.5 flex-1 rounded-full" style={{ background: c }} />
                  ))}
                </span>
              )}
            </li>
          ))}
        </ol>
      </figure>
    }>
      <p>{t('home.season.text')}</p>
    </Section>
  )
}

const friends = [
  { id: 'b7e1c0d2-trail-friend-1', name: 'Léa' },
  { id: 'a31f9e44-trail-friend-2', name: 'Tomás' },
  { id: '5c02d8aa-trail-friend-3', name: 'Ines' },
]

const visibility = ['private', 'friends', 'public'] as const

function Together() {
  const { t } = useTranslation()
  return (
    <Section title={t('home.together.title')} aside={
      <div className="grid gap-4">
        <figure className="border-line bg-paper-2 flex items-center justify-between gap-4 rounded-[28px] border p-5 sm:p-7">
          <figcaption>
            <div className="font-semibold">{t('home.together.tagged')}</div>
            <div className="text-ink-soft text-sm">{t('home.together.taggedText')}</div>
          </figcaption>
          <ul className="flex -space-x-3">
            {friends.map((f) => (
              <li key={f.id} className="bg-paper ring-paper-2 size-12 overflow-hidden rounded-[27%] ring-4">
                <Critter id={f.id} title={f.name} />
              </li>
            ))}
          </ul>
        </figure>
        <fieldset className="border-line rounded-[28px] border p-2">
          <legend className="sr-only">{t('home.together.who')}</legend>
          {visibility.map((v, k) => (
            <div key={v} className={`flex items-start gap-3 rounded-[20px] p-4 ${k === 1 ? 'bg-paper-2' : ''}`}>
              <span
                className={`mt-0.5 grid size-5 shrink-0 place-items-center rounded-full border-2 ${k === 1 ? 'border-trail' : 'border-ink/25'}`}
                aria-hidden
              >
                {k === 1 && <span className="bg-trail size-2 rounded-full" />}
              </span>
              <div>
                <div className="font-semibold">{t(`settings.${v}`)}</div>
                <div className="text-ink-soft text-sm">{t(`home.together.${v}`)}</div>
              </div>
            </div>
          ))}
        </fieldset>
      </div>
    }>
      <p>{t('home.together.text')}</p>
    </Section>
  )
}

// Translated under home.details.<key>.
const details = ['tracks', 'sensors', 'original', 'maps'] as const

function Details() {
  const { t } = useTranslation()
  return (
    <section className="border-line mx-auto max-w-7xl border-t px-4 py-20 sm:px-8 md:py-28">
      <h2 className="font-display max-w-[16ch] text-[clamp(2rem,4vw,3.25rem)] leading-[1] font-bold tracking-[-0.03em] text-balance">
        {t('home.details.title')}
      </h2>
      <dl className="mt-12 grid gap-x-12 gap-y-10 sm:grid-cols-2 lg:grid-cols-4">
        {details.map((d) => (
          <div key={d}>
            <dt className="font-display text-xl font-semibold tracking-tight">{t(`home.details.${d}.term`)}</dt>
            <dd className="text-ink-soft mt-2 leading-relaxed">{t(`home.details.${d}.text`)}</dd>
          </div>
        ))}
      </dl>
    </section>
  )
}

function Closing() {
  const { t } = useTranslation()
  return (
    <section className="relative overflow-hidden">
      <svg
        viewBox={`0 0 ${MAP_W} ${MAP_H}`}
        preserveAspectRatio="xMidYMid slice"
        className="absolute inset-0 size-full opacity-60"
        aria-hidden
      >
        <g fill="none" stroke="var(--contour)" strokeWidth={0.8} opacity={0.5}>
          {contourPaths.filter((c) => c.index).map((c, k) => (
            <path key={k} d={c.d} />
          ))}
        </g>
      </svg>
      <div className="relative mx-auto flex max-w-7xl flex-col items-start px-4 py-24 sm:px-8 md:py-36">
        <h2 className="font-display max-w-[14ch] text-[clamp(2.5rem,6vw,5rem)] leading-[0.95] font-bold tracking-[-0.035em] text-balance">
          {t('home.closing.title')}
        </h2>
        <p className="text-ink-soft mt-5 max-w-[30rem] text-lg leading-relaxed">
          {t('home.closing.text')}
        </p>
        <div className="mt-8 flex flex-wrap items-center gap-3">
          <a href="/register" className="bg-trail hover:bg-trail/90 rounded-full px-6 py-3 font-semibold text-white">
            {t('home.createAnAccount')}
          </a>
          <a href="/login" className="hover:bg-ink/5 rounded-full px-5 py-3 font-medium">
            {t('common.signIn')}
          </a>
        </div>
      </div>
    </section>
  )
}

function Footer() {
  const { t } = useTranslation()
  return (
    <footer className="border-line text-ink-soft mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-4 border-t px-4 py-8 text-sm sm:px-8">
      <span className="flex items-center gap-2">
        <LogoMark className="size-4" />
        kipitrek
      </span>
      <a href="https://github.com/kipit-labs/kipitrek" className="hover:text-ink rounded underline-offset-4 hover:underline">
        {t('home.source')}
      </a>
    </footer>
  )
}


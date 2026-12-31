// The demo's made-up hikes, entered through the app's own requests: the server checks them as it does anyone's. Its
// clock goes from last year to now meanwhile, so they have a past. Léa, Tomás and Ines are the home page's.
import { updateHike, uploadHikes, type Hike, type HikeUpdate } from '@/features/hikes/api'
import i18n from '@/i18n'
import { api } from '@/lib/api'
import type { User } from '@/lib/auth'

import { chance } from './chance'
import type { Order } from './protocol'
import { gpx, type RouteId } from './track'

const DAY = 86_400_000

type Walk = { route: RouteId; at: number; fitness?: number }

/** The routes for winter and spring, then those free of snow from June to October, in the order they are walked. */
const low: RouteId[] = ['prarion', 'semnoz', 'andey', 'lanfon', 'nivolet', 'veyrier', 'semnoz', 'parmelan', 'andey', 'lanfon']
const high: RouteId[] = [
  'posettes', 'tardevant', 'lac-blanc', 'tournette', 'aig-houches', 'jovet', 'mole', 'charmant', 'mont-joly', 'balcon-nord', 'presset', 'crozet',
  'gramusset', 'chamechaude', 'albert', 'anterne', 'parmelan', 'bonhomme', 'crolles', 'lac-cornu', 'parstire', 'tricot', 'colon', 'chalune',
  'lac-blanc', 'aig-croche', 'pormenaz', 'colombier', 'brevent', 'balcon-sud',
]

/** When a hike of that day starts: in the morning, in the Alps. */
const morning = (day: Date, hour = 6) => Date.UTC(day.getFullYear(), day.getMonth(), day.getDate(), hour, Math.floor(chance(day.getTime() / DAY) * 50))

/** Nora's, from January last year to two days ago: most weekends in summer and lately, one in two otherwise. */
export function season(now: Date): Walk[] {
  const walks: Walk[] = []
  let [lows, highs] = [0, 0]
  const last = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 2)
  const walk = (day: Date, chosen?: RouteId) => {
    const summer = day.getMonth() >= 5 && day.getMonth() <= 9
    const route = chosen ?? (summer ? high[highs++ % high.length] : low[lows++ % low.length])
    // Fitter as the months go by.
    walks.push({ route, at: morning(day, summer ? 5 : 7), fitness: 0.94 + 0.08 * chance(walks.length) + walks.length * 0.0012 })
  }
  for (let day = new Date(now.getFullYear() - 1, 0, 4), week = 0; day < last; day = new Date(day.getFullYear(), day.getMonth(), day.getDate() + 7), week++) {
    const month = day.getMonth()
    const recent = last.getTime() - day.getTime() < 40 * DAY
    if (recent || chance(week) < (month >= 5 && month <= 9 ? 0.8 : 0.5)) walk(day)
  }
  // The map opens on it: one worth seeing.
  walk(last, last.getMonth() >= 5 && last.getMonth() <= 9 ? 'lac-blanc' : 'veyrier')
  // The calendar opens on this month: not on an empty one in its first days.
  const today = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  if (now.getDate() <= 2 && now.getTime() > morning(today, 10)) walks.push({ route: 'andey', at: morning(today, 6) })
  return walks
}

export async function seed(order: (o: Order) => Promise<unknown>, progress: (done: number) => void) {
  const say = (en: string, fr: string) => (i18n.language === 'fr' ? fr : en)
  const names: Record<RouteId, string> = {
    'lac-blanc': say('Lac Blanc by the ladders', 'Lac Blanc par les échelles'),
    'lac-blanc-loop': say('Lac Blanc from Argentière', 'Lac Blanc depuis Argentière'),
    'aig-houches': say('Aiguillette des Houches loop', 'Boucle de l’Aiguillette des Houches'),
    brevent: say('Le Brévent, down to Chamonix', 'Le Brévent, descente sur Chamonix'),
    'balcon-sud': say('Grand Balcon Sud', 'Grand Balcon Sud'),
    'balcon-nord': say('Grand Balcon Nord to Montenvers', 'Grand Balcon Nord jusqu’au Montenvers'),
    posettes: say('Aiguillette des Posettes and Col de Balme', 'Aiguillette des Posettes et col de Balme'),
    albert: say('Albert Premier hut', 'Refuge Albert Ier'),
    'lac-cornu': say('Lac Cornu', 'Lac Cornu'),
    tricot: say('Col de Tricot and Miage', 'Col de Tricot et Miage'),
    jovet: say('Jovet lakes', 'Lacs Jovet'),
    bonhomme: say('Col de la Croix du Bonhomme', 'Col de la Croix du Bonhomme'),
    prarion: say('Le Prarion', 'Le Prarion'),
    'mont-joly': say('Mont Joly', 'Mont Joly'),
    'aig-croche': say('Mont Joly to Aiguille Croche ridge', 'Crête du mont Joly à l’Aiguille Croche'),
    parmelan: say('Le Parmelan', 'Le Parmelan'),
    veyrier: say('Mont Veyrier', 'Mont Veyrier'),
    tournette: say('La Tournette', 'La Tournette'),
    semnoz: say('Semnoz, Crêt de Châtillon', 'Semnoz, crêt de Châtillon'),
    lanfon: say('Under the Dents de Lanfon', 'Sous les dents de Lanfon'),
    tardevant: say('Lac de Tardevant', 'Lac de Tardevant'),
    gramusset: say('Gramusset hut', 'Refuge de Gramusset'),
    andey: say('Pointe d’Andey', 'Pointe d’Andey'),
    mole: say('Le Môle', 'Le Môle'),
    anterne: say('Col and Lac d’Anterne', 'Col et lac d’Anterne'),
    pormenaz: say('Lac de Pormenaz', 'Lac de Pormenaz'),
    parstire: say('Roche Parstire over Roselend', 'Roche Parstire, au-dessus de Roselend'),
    presset: say('Presset hut and the Pierra Menta', 'Refuge de Presset et Pierra Menta'),
    chamechaude: say('Chamechaude', 'Chamechaude'),
    charmant: say('Charmant Som', 'Charmant Som'),
    crolles: say('Dent de Crolles', 'Dent de Crolles'),
    nivolet: say('Croix du Nivolet', 'Croix du Nivolet'),
    crozet: say('Lac du Crozet', 'Lac du Crozet'),
    colon: say('Grand Colon', 'Grand Colon'),
    vanoise: say('Col de la Vanoise', 'Col de la Vanoise'),
    colombier: say('Colombier d’Aillon', 'Colombier d’Aillon'),
    chalune: say('Pointe de Chalune', 'Pointe de Chalune'),
    coux: say('Col de Coux', 'Col de Coux'),
  }
  const lake = say('lake', 'lac')
  const summit = say('summit', 'sommet')
  const ridge = say('ridge', 'crête')
  const hut = say('hut', 'refuge')
  const labels: Partial<Record<RouteId, string[]>> = {
    'lac-blanc': [lake], 'lac-blanc-loop': [lake], 'aig-houches': [ridge, summit], brevent: [summit], posettes: [ridge, summit], albert: [hut],
    'lac-cornu': [lake], jovet: [lake, hut], bonhomme: [hut], 'mont-joly': [summit], 'aig-croche': [ridge, summit], parmelan: [summit], tournette: [summit],
    tardevant: [lake], gramusset: [hut], mole: [summit], anterne: [hut, lake], pormenaz: [lake], presset: [hut], chamechaude: [summit], crolles: [summit],
    crozet: [lake], veyrier: [summit], semnoz: [summit], prarion: [summit], andey: [summit], nivolet: [summit], colon: [lake, summit], chalune: [summit],
  }
  const notes: Partial<Record<RouteId, string>> = {
    'lac-blanc': say('Six ibex on the path under the ladders. Go early: the hut is full by eleven.', 'Six bouquetins sur le sentier sous les échelles. Partir tôt : le refuge est plein dès onze heures.'),
    tournette: say('Chains near the top, fine when dry. Take two litres of water, there is none after the hut.', 'Des chaînes près du sommet, sans souci par temps sec. Prendre deux litres d’eau, plus rien après le refuge.'),
    veyrier: say('Sunrise over the lake, then coffee in town.', 'Lever de soleil sur le lac, puis café en ville.'),
    anterne: say('Snow left on the north side of the pass until July.', 'De la neige sur le versant nord du col jusqu’en juillet.'),
  }

  const send = <T>(method: string, path: string, body?: unknown) => api<T>(path, { method, body: body ? JSON.stringify(body) : undefined })
  // Made up on each visit, for accounts that go with the tab: no one could use them.
  const password = crypto.randomUUID()
  const email = (name: string) => `${name}@example.com`
  const join = async (name: string, address: string) => {
    const me = await send<User>('POST', '/auth/register', { email: email(address), name, password })
    await send('PATCH', '/me', { visibility: 'friends' })
    return me
  }
  const signIn = (address: string) => send('POST', '/auth/login', { email: email(address), password })
  const signOut = () => send('POST', '/auth/logout')
  const befriend = (who: User) => send('PUT', `/social/friends/${who.id}`)
  const tag = (hike: Hike, who: User) => send('PUT', `/hikes/${hike.id}/participants/${who.id}`)
  const cheer = (hike: Hike) => send('PUT', `/hikes/${hike.id}/kudos`)
  const comment = (hike: Hike, body: string) => send('POST', `/hikes/${hike.id}/comments`, { body })

  const now = new Date()
  const walks = season(now)
  let sent = 0
  /** Uploads a person's walks, oldest first, and gives the hikes they made. */
  const upload = async (walks: Walk[], planned = false) => {
    const hikes: Hike[] = []
    for (let i = 0; i < walks.length; i += 8) {
      const files = walks.slice(i, i + 8).map((w) => new File([gpx(w.route, names[w.route], planned ? undefined : w.at, w.fitness)], `${w.route}.gpx`))
      for (const r of await uploadHikes({ files, planned })) {
        if (!r.hike) throw new Error(`${r.filename}: ${r.error}`)
        hikes.push(r.hike)
      }
      progress((++sent * 8) / (walks.length + 40)) // the friends', the planned ones, and the rest
    }
    return hikes
  }

  const ago = (days: number) => order({ ago: days * DAY })
  const day = (days: number) => morning(new Date(now.getTime() - days * DAY))

  await ago(420)
  const nora = await send<User>('POST', '/auth/setup', { setupToken: 'demo', email: email('nora'), name: 'Nora', password })
  await send('PATCH', '/me', { visibility: 'friends', language: i18n.language })
  const hikes = await upload(walks)
  await Promise.all(hikes.map((h, i) => {
    const { route } = walks[i]
    const update: HikeUpdate = { labels: labels[route], notes: walks.findLastIndex((w) => w.route === route) === i ? notes[route] : undefined }
    return update.labels || update.notes ? updateHike({ id: h.id, ...update }) : undefined
  }))
  await upload([{ route: 'vanoise', at: 0 }, { route: 'coux', at: 0 }], true)
  await signOut()

  await ago(400)
  const lea = await join('Léa', 'lea')
  const leas = await upload([{ route: 'aig-croche', at: day(310) }, { route: 'crolles', at: day(150), fitness: 1.1 }, { route: 'colon', at: day(41), fitness: 1.1 }, { route: 'semnoz', at: day(18), fitness: 1.15 }, { route: 'lanfon', at: day(4), fitness: 1.1 }])
  await befriend(nora)
  await signOut()
  await ago(390)
  const tomas = await join('Tomás', 'tomas')
  const his = await upload([{ route: 'mole', at: day(260), fitness: 0.9 }, { route: 'chamechaude', at: day(75), fitness: 0.95 }, { route: 'nivolet', at: day(25), fitness: 0.9 }, { route: 'andey', at: day(8), fitness: 0.95 }])
  await befriend(nora)
  await signOut()

  // Nora is back: friends with both, on some hikes together.
  await ago(9)
  await signIn('nora')
  await befriend(lea)
  await befriend(tomas)
  const recent = hikes.slice().sort((a, b) => b.startedAt!.localeCompare(a.startedAt!))
  for (const [i, who] of [[1, lea], [2, tomas], [4, lea], [4, tomas], [9, lea], [14, tomas]] as const) await tag(recent[i], who)
  await cheer(leas[3])
  await cheer(his[2])
  await comment(leas[3], say('That view of the lake! What time did you start?', 'Cette vue sur le lac ! Tu es partie à quelle heure ?'))
  await signOut()

  await ago(1.4)
  await signIn('lea')
  await tag(leas[4], nora)
  await comment(leas[3], say('Before six, for the sunrise. Worth it.', 'Avant six heures, pour le lever du soleil. Ça valait le coup.'))
  await cheer(recent[0])
  await cheer(recent[1])
  await comment(recent[0], say('Faster than last time! Same again next weekend?', 'Plus vite que la dernière fois ! On remet ça le week-end prochain ?'))
  await signOut()
  await ago(0.6)
  await signIn('tomas')
  await cheer(recent[0])
  await cheer(recent[2])
  await comment(recent[2], say('My legs still remember that climb.', 'Mes jambes se souviennent encore de cette montée.'))
  await signOut()
  await ago(0.2)
  await join('Ines', 'ines')
  await befriend(nora)
  await signOut()

  await ago(0)
  await order('weather')
  await signIn('nora')
}

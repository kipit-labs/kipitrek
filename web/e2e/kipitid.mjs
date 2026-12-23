// kipitid's apps' API (/api/v1) for the UI tests, on the fake provider (oidc.mjs run with "kipitid"): its people,
// their friendships and an event log the app pulls, poked after each change. The client module's own tests hold it
// to kipitid's rules; this one is just enough of them for kipitrek's friend journey in a browser.

const pageSize = 500

/** Everyone's picture: a grey square, 8 pixels wide. */
const jpeg = Buffer.from(
  '/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDACgcHiMeGSgjISMtKygwPGRBPDc3PHtYXUlkkYCZlo+AjIqgtObDoKrarYqMyP/L2u71////m8H////6/+b9//j/wAALCAAIAAgBAREA/8QAFAABAAAAAAAAAAAAAAAAAAAAA//EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AN//Z',
  'base64',
)

/** A world of people for the app at appURL, whose client credentials are client. */
export function kipitidWorld(appURL, client) {
  const epoch = `e2e-${Date.now()}` // a new world each run: the app takes a snapshot
  const users = new Map() // subject → user
  const friendships = new Map() // "a|b" sorted → friendship
  const blocks = new Map() // "blocker|blocked" → block
  const deleted = []
  const events = []
  const waiting = [] // { seq, done }: tests waiting for the app to pull up to seq
  const key = (a, b) => [a, b].sort().join('|')

  function poke() {
    fetch(`${appURL}/api/kipitid/poke`, { method: 'POST' }).catch(() => {}) // a lost poke only delays
  }

  function event(kind, subject, other = '', row = {}) {
    events.push({ seq: events.length + 1, at: new Date().toISOString(), kind, subject, other, ...row })
    poke()
    return events.length
  }

  const upserted = (u) => event('user.upserted', u.subject, '', { user: { ...u } })
  const friendshipChanged = (f) => event('friendship.upserted', f.requester, f.addressee, { friendship: { ...f } })

  /** Resolves once the app pulled the changes up to seq. */
  function pulled(seq) {
    return new Promise((done) => waiting.push({ seq, done }))
  }

  function json(res, status, body) {
    res.writeHead(status, { 'Content-Type': 'application/json' })
    res.end(body === undefined ? '' : JSON.stringify(body))
  }

  const fail = (res, status, code) => json(res, status, { error: code, code })

  async function read(req) {
    let raw = ''
    for await (const chunk of req) raw += chunk
    return raw ? JSON.parse(raw) : {}
  }

  function addFriend(from, to) {
    if (from === to) return { status: 400, code: 'self_friend' }
    const f = friendships.get(key(from, to))
    if (!f) {
      const nf = { requester: from, addressee: to, accepted: false, createdAt: new Date().toISOString() }
      friendships.set(key(from, to), nf)
      friendshipChanged(nf)
      return { relation: 'outgoing' }
    }
    if (f.accepted) return { relation: 'friends' }
    if (f.requester === from) return { relation: 'outgoing' }
    Object.assign(f, { accepted: true, acceptedAt: new Date().toISOString() })
    friendshipChanged(f)
    return { relation: 'friends' }
  }

  function removeFriendship(a, b) {
    const f = friendships.get(key(a, b))
    if (!f) return false
    friendships.delete(key(a, b))
    event('friendship.deleted', f.requester, f.addressee)
    return true
  }

  function block(blocker, blocked) {
    removeFriendship(blocker, blocked)
    const k = `${blocker}|${blocked}`
    if (blocks.has(k)) return
    blocks.set(k, { blocker, blocked, createdAt: new Date().toISOString() })
    event('block.upserted', blocker, blocked, { block: blocks.get(k) })
  }

  function unblock(blocker, blocked) {
    if (!blocks.delete(`${blocker}|${blocked}`)) return false
    event('block.deleted', blocker, blocked)
    return true
  }

  return {
    /** A sign-in at the provider is someone of the world. */
    signedIn(person) {
      if (!users.has(person.sub)) {
        const u = { subject: person.sub, name: person.name ?? '', language: '', unit: 'kg', visibility: 'friends', banned: false }
        users.set(u.subject, u)
        upserted(u)
      }
    },

    /** Answers /api/v1 and the tests' /test routes; false for any other path. */
    async handle(req, res, url) {
      if (url.pathname === '/test/delete' && req.method === 'POST') {
        // A test's cleanup: their account deleted at kipitid, answered once the app pulled it.
        const { subject } = await read(req)
        if (!users.has(subject)) return json(res, 204), true
        for (const f of [...friendships.values()]) {
          if (f.requester === subject || f.addressee === subject) removeFriendship(f.requester, f.addressee)
        }
        for (const b of [...blocks.values()]) if (b.blocker === subject || b.blocked === subject) unblock(b.blocker, b.blocked)
        users.delete(subject)
        deleted.push(subject)
        await pulled(event('user.deleted', subject))
        return json(res, 204), true
      }
      if (url.pathname === '/test/profile' && req.method === 'POST') {
        // A change on kipitid's account page, answered once the app pulled it.
        const { subject, ...change } = await read(req)
        const u = users.get(subject)
        if (!u) return fail(res, 404, 'unknown_user'), true
        Object.assign(u, change)
        await pulled(upserted(u))
        return json(res, 204), true
      }
      if (url.pathname === '/test/blocks') return json(res, 200, [...blocks.values()]), true
      if (!url.pathname.startsWith('/api/v1/')) return false
      const auth = Buffer.from((req.headers.authorization ?? '').replace(/^Basic /, ''), 'base64').toString()
      if (auth !== `${client.id}:${client.secret}`) return fail(res, 401, 'invalid_client'), true
      const path = url.pathname.slice('/api/v1'.length)

      if (path === '/snapshot' && req.method === 'GET') {
        return json(res, 200, { epoch, cursor: events.length, users: [...users.values()], friendships: [...friendships.values()], blocks: [...blocks.values()], deleted }), true
      }
      if (path === '/changes' && req.method === 'GET') {
        const after = Number(url.searchParams.get('after'))
        if (!(after >= 0) || after > events.length) return fail(res, 410, 'cursor_gone'), true
        const end = Math.min(after + pageSize, events.length)
        for (const w of waiting.filter((w) => w.seq <= after)) {
          waiting.splice(waiting.indexOf(w), 1)
          w.done()
        }
        // Asking after seq says the app applied it: one waited for comes in this page, so poke for the next pull.
        if (waiting.some((w) => w.seq <= end)) setTimeout(poke, 0)
        return json(res, 200, { epoch, cursor: end, more: end < events.length, events: events.slice(after, end) }), true
      }
      const picture = path.match(/^\/users\/([^/]+)\/picture\/([^/]+)$/)?.map(decodeURIComponent)
      if (picture && req.method === 'GET') {
        if (users.get(picture[1])?.picture !== picture[2]) return fail(res, 404, 'no_picture'), true
        res.writeHead(200, { 'Content-Type': 'image/jpeg' })
        return res.end(jpeg), true
      }
      const body = await read(req)
      const acting = (s) => users.has(s)
      if (path === '/friendships' && req.method === 'POST') {
        if (!acting(body.from) || !acting(body.to)) return fail(res, 404, 'unknown_user'), true
        const r = addFriend(body.from, body.to)
        return (r.code ? fail(res, r.status, r.code) : json(res, 200, r)), true
      }
      if (path === '/friendships' && req.method === 'DELETE') {
        return (removeFriendship(body.from, body.to) ? json(res, 204) : fail(res, 404, 'not_found')), true
      }
      if (path === '/blocks' && req.method === 'PUT') {
        if (!acting(body.from) || !acting(body.to)) return fail(res, 404, 'unknown_user'), true
        block(body.from, body.to)
        return json(res, 204), true
      }
      if (path === '/blocks' && req.method === 'DELETE') {
        return (unblock(body.from, body.to) ? json(res, 204) : fail(res, 404, 'not_found')), true
      }
      if (path === '/import/friendships' && req.method === 'POST') {
        let merged = 0
        for (const f of body.friendships ?? []) {
          if (!acting(f.requester) || !acting(f.addressee) || f.requester === f.addressee) continue
          const have = friendships.get(key(f.requester, f.addressee))
          if (have && (have.accepted || (have.requester === f.requester && !f.accepted))) continue
          if (have) Object.assign(have, { accepted: true, acceptedAt: new Date().toISOString() })
          const nf = have ?? { ...f, createdAt: new Date().toISOString() }
          friendships.set(key(f.requester, f.addressee), nf)
          friendshipChanged(nf)
          merged++
        }
        return json(res, 200, { merged }), true
      }
      return fail(res, 404, 'not_found'), true
    },
  }
}

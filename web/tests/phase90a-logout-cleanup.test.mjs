import test from 'node:test'
import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import { readFileSync } from 'node:fs'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'
const require = createRequire(import.meta.url)

function loadUseAuth(localStorage, router) {
  const source = readFileSync(new URL('../src/composables/useAuth.ts', import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022, esModuleInterop: true },
  })
  const exports = {}
  const deps = {
    'vue-router': { useRouter: () => router },
  }
  runInNewContext(outputText, {
    exports,
    require: name => deps[name] ?? require(name),
    localStorage,
    fetch: async () => ({ ok: false, status: 401 }),
    window: undefined,
  })
  return exports
}

test('Phase 90A: Layout.vue delegates logout to useAuth().logout() without leaving username residue', () => {
  const source = readFileSync(new URL('../src/views/Layout.vue', import.meta.url), 'utf8')
  assert.match(source, /import\s+\{\s*useAuth\s*\}\s+from\s+'\.\.\/composables\/useAuth'/)
  assert.match(source, /useAuth\(\)/)
  assert.match(source, /authLogout\(\)/)
  assert.doesNotMatch(source, /localStorage\.removeItem\('token'\)/)
})

test('Phase 90A: useAuth().logout() clears token/username, resets auth refs, and navigates to /login', () => {
  const store = new Map([
    ['token', 'test-jwt-value'],
    ['username', 'test-admin'],
  ])
  const localStorage = {
    getItem: key => (store.has(key) ? store.get(key) : null),
    setItem: (key, val) => store.set(key, String(val)),
    removeItem: key => store.delete(key),
  }
  const pushed = []
  const router = { push: path => { pushed.push(path) } }
  const { useAuth } = loadUseAuth(localStorage, router)
  const auth = useAuth()

  auth.setToken('active-jwt-value')
  assert.equal(auth.isAuthenticated.value, true)
  assert.equal(auth.token.value, 'active-jwt-value')
  assert.equal(auth.authStatus.value, 'authenticated')
  assert.equal(localStorage.getItem('username'), 'test-admin')

  auth.logout()

  assert.equal(localStorage.getItem('token'), null)
  assert.equal(localStorage.getItem('username'), null)
  assert.equal(auth.isAuthenticated.value, false)
  assert.equal(auth.token.value, null)
  assert.equal(auth.authStatus.value, 'unauthenticated')
  assert.equal(auth.authError.value, '')
  assert.deepEqual(pushed, ['/login'])
})

import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { runInNewContext } from 'node:vm'
import ts from 'typescript'

function loadLocaleObject(relPath) {
  const source = readFileSync(new URL(relPath, import.meta.url), 'utf8')
  const { outputText } = ts.transpileModule(source, {
    compilerOptions: {
      module: ts.ModuleKind.CommonJS,
      target: ts.ScriptTarget.ES2022,
      esModuleInterop: true,
    },
  })
  const exports = {}
  runInNewContext(outputText, { exports })
  return exports.default
}

function collectLeafKeys(obj, prefix = '', out = new Set()) {
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) {
    out.add(prefix)
    return out
  }
  for (const [k, v] of Object.entries(obj)) {
    const next = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      collectLeafKeys(v, next, out)
    } else {
      out.add(next)
    }
  }
  return out
}

const TARGET_FILES = [
  'views/SettingsPage.vue',
  'composables/useTheme.ts',
  'views/Subscriptions.vue',
  'components/settings/SettingsNotifyTab.vue',
  'components/settings/SettingsAccountTab.vue',
  'components/v2/ThemeStudioDrawer.vue',
  'composables/useVersion.ts',
  'components/settings/SettingsCustomRegexTab.vue',
  'components/settings/SettingsLogsTab.vue',
]

// 显式白名单：后端契约关键字、默认媒体路径占位符与调试 console.error 日志
const CONTRACT_WHITELIST = {
  'views/SettingsPage.vue': [
    /l\.includes\('插件'\)/,
    /placeholder:\s*'\.\/TV\/Media\/番剧'/,
    /placeholder:\s*'\.\/TV\/Media\/剧场版'/,
    /console\.error\(/,
  ],
  'views/Subscriptions.vue': [
    /payload\.message\.includes\('已添加下载'\)/,
    /payload\.message\.includes\('获取到'\)/,
  ],
}

function stripCommentsFromLine(line) {
  let s = line
  // 移除 HTML 注释
  s = s.replace(/<!--[\s\S]*?-->/g, '')
  // 移除行内 /* ... */ 注释
  s = s.replace(/\/\*[\s\S]*?\*\//g, '')
  // 移除非 URL 中的 // 行注释
  const trimmed = s.trim()
  if (trimmed.startsWith('//') || trimmed.startsWith('*') || trimmed.startsWith('/*')) {
    return ''
  }
  // 去掉非字符串后的行尾 // 注释（简单安全处理：仅当 // 前有空格且不在引号内时）
  let inSingle = false
  let inDouble = false
  let inBacktick = false
  for (let i = 0; i < s.length - 1; i++) {
    const ch = s[i]
    const prev = i > 0 ? s[i - 1] : ''
    if (ch === "'" && !inDouble && !inBacktick && prev !== '\\') inSingle = !inSingle
    else if (ch === '"' && !inSingle && !inBacktick && prev !== '\\') inDouble = !inDouble
    else if (ch === '`' && !inSingle && !inDouble && prev !== '\\') inBacktick = !inBacktick
    else if (!inSingle && !inDouble && !inBacktick && ch === '/' && s[i + 1] === '/') {
      return s.slice(0, i)
    }
  }
  return s
}

test('zh.ts 与 en.ts 词条键 100% 对称且保留关键既有契约键', () => {
  const zh = loadLocaleObject('../src/locales/zh.ts')
  const en = loadLocaleObject('../src/locales/en.ts')

  const zhKeys = collectLeafKeys(zh)
  const enKeys = collectLeafKeys(en)

  const missingInEn = [...zhKeys].filter(k => !enKeys.has(k))
  const missingInZh = [...enKeys].filter(k => !zhKeys.has(k))

  assert.deepEqual(missingInEn, [], `en.ts 缺失键: ${missingInEn.join(', ')}`)
  assert.deepEqual(missingInZh, [], `zh.ts 缺失键: ${missingInZh.join(', ')}`)

  // 严禁删改 settings.p4 与 settings.tabs.relay
  assert.ok(zh.settings?.p4 && Object.keys(zh.settings.p4).length > 0, 'settings.p4 必须保留')
  assert.equal(zh.settings?.tabs?.relay, '远程中转下载')
})

test('Phase 10 覆盖的 9 个前端文件不存在残留的面向用户硬编码中文 UI 文案', () => {
  const cjkRe = /[\u4e00-\u9fff]/
  const violations = []

  for (const rel of TARGET_FILES) {
    const content = readFileSync(new URL('../src/' + rel, import.meta.url), 'utf8')
    const rules = CONTRACT_WHITELIST[rel] || []
    const lines = content.split('\n')
    let inBlockComment = false

    lines.forEach((rawLine, idx) => {
      let line = rawLine
      if (inBlockComment) {
        const endIdx = line.indexOf('*/')
        if (endIdx === -1) return
        line = line.slice(endIdx + 2)
        inBlockComment = false
      }
      const startBlock = line.indexOf('/*')
      if (startBlock !== -1 && line.indexOf('*/', startBlock + 2) === -1) {
        line = line.slice(0, startBlock)
        inBlockComment = true
      }

      const cleaned = stripCommentsFromLine(line)
      if (!cjkRe.test(cleaned)) return
      if (rules.some(re => re.test(cleaned))) return

      violations.push(`${rel}:${idx + 1}: ${cleaned.trim()}`)
    })
  }

  assert.deepEqual(violations, [], `发现残留硬编码中文:\n${violations.join('\n')}`)
})

test('关键后端契约与测试不变量完整保留', () => {
  const sseSrc = readFileSync(new URL('../src/composables/useSubscriptionEventStream.ts', import.meta.url), 'utf8')
  assert.match(sseSrc, /ADDED_STAGES\s*=\s*new Set\(\['added',\s*'download_added'\]\)/)
  assert.match(sseSrc, /FETCHED_STAGES\s*=\s*new Set\(\['fetched',\s*'candidates_fetched'\]\)/)

  const settingsSrc = readFileSync(new URL('../src/views/SettingsPage.vue', import.meta.url), 'utf8') + '\n' + readFileSync(new URL('../src/composables/useSettingsPageState.ts', import.meta.url), 'utf8')
  assert.match(settingsSrc, /l\.includes\('插件'\)/)
  assert.match(settingsSrc, /\.\/TV\/Media\/番剧/)
  assert.match(settingsSrc, /\.\/TV\/Media\/剧场版/)

  const notifySrc = readFileSync(new URL('../src/components/settings/SettingsNotifyTab.vue', import.meta.url), 'utf8')
  for (const enumVal of ['success', 'failed', 'dlq', 'WeChat', 'DingTalk', 'Feishu', 'ServerChan', 'Email']) {
    assert.match(notifySrc, new RegExp(`<option value="${enumVal}">`), `保留枚举 option value="${enumVal}"`)
  }

  const themeSrc = [
    readFileSync(new URL('../src/composables/useTheme.ts', import.meta.url), 'utf8'),
    readFileSync(new URL('../src/composables/themePresets.ts', import.meta.url), 'utf8'),
    readFileSync(new URL('../src/composables/themeValidator.ts', import.meta.url), 'utf8'),
  ].join('\n')
  assert.match(themeSrc, /id:\s*'neo-tokyo-custom'/)
  assert.match(themeSrc, /schema:\s*'anigo-theme-v1'/)
})

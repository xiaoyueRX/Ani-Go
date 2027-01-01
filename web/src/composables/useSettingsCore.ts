import { ref, computed, watch, type Ref } from 'vue'
import request from '../utils/request'
import { downloaderForms, downloaderProbe, type DownloaderType } from '../utils/setupDownloader'
import { currentVersion, useVersion } from './useVersion'
import { useAuth } from './useAuth'

export interface UseSettingsCoreOptions {
  t: (key: string, params?: Record<string, any>) => string
  router: { push: (to: any) => any }
  settings: Ref<Record<string, string>>
  activeTab: Ref<string>
  isPluginActive: (id: string) => boolean
  defaultMediaPaths: { anime: string; movie: string }
}

export function useSettingsCore(options: UseSettingsCoreOptions) {
  const { t, router, settings, activeTab, isPluginActive, defaultMediaPaths } = options

  let savedSettings: Record<string, string> = {}
  const savingSettings = ref(false)
  let settingsRead = 0
  const settingsReady = ref(false)
  const loading = ref(true)
  const error = ref('')
  const saved = ref(false)
  const showPasswords = ref<Set<string>>(new Set())

type MirrorDomainTab = 'mikan' | 'bangumi'
type MirrorResult = { domain: string; latency_ms: number; ok: boolean }
const mirrorDomainKey = (tab = activeTab.value): MirrorDomainTab => tab === 'bangumi' ? 'bangumi' : 'mikan'
const mirrorTestingByTab = ref<Record<MirrorDomainTab, boolean>>({ mikan: false, bangumi: false })
const mirrorResultsByTab = ref<Record<MirrorDomainTab, MirrorResult[]>>({ mikan: [], bangumi: [] })
const selectedMirrorByTab = ref<Record<MirrorDomainTab, string>>({ mikan: '', bangumi: '' })
const mirrorTesting = computed(() => mirrorTestingByTab.value[mirrorDomainKey()])
const mirrorResults = computed<MirrorResult[]>({
  get: () => mirrorResultsByTab.value[mirrorDomainKey()],
  set: (val) => { mirrorResultsByTab.value[mirrorDomainKey()] = val },
})
const selectedMirror = computed<string>({
  get: () => selectedMirrorByTab.value[mirrorDomainKey()],
  set: (val) => { selectedMirrorByTab.value[mirrorDomainKey()] = val },
})
const bgmGuardRefreshTick = ref(0)

function syncSelectedMirror(tab: string) {
  const bucket = mirrorDomainKey(tab)
  if (!selectedMirrorByTab.value[bucket]) {
    const key = bucket === 'bangumi' ? 'BGMTV_DOMAIN' : 'MIKAN_DOMAIN'
    selectedMirrorByTab.value[bucket] = getVal(key)
  }
}

// 管理员头像上传与校验
const avatarUploading = ref(false)
const avatarFileInput = ref<HTMLInputElement | null>(null)
const avatarError = ref('')
const avatarSuccess = ref('')

// 账户密码修改
const oldPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const changingPassword = ref(false)
const passwordMsg = ref('')
const passwordError = ref('')

// 版本与更新检测
const { latestVersion, hasNewVersion, checkGitHubUpdate, updating, triggerUpdate, canSelfUpdate } = useVersion()
const checkingUpdate = ref(false)
const manualCheckMsg = ref('')
const manualCheckMsgType = ref<'success' | 'error'>('success')
const manualCheckResult = ref<string>('')



interface FieldDef {
  label: string
  key: string
  placeholder: string
  type?: 'text' | 'password' | 'select' | 'switch'
  hint?: string
  testChannel?: string
  testDownloader?: DownloaderType | 'current'
  selectOptions?: { label: string; value: string }[]
}

interface SectionDef {
  title: string
  desc: string
  fields: FieldDef[]
}

const sectionsByTab = computed<Record<string, SectionDef[]>>(() => ({
  paths: [
    {
      title: t('settings.sections.pathsStorage'),
      desc: t('settings.sections.pathsStorageDesc'),
      fields: [
        { label: t('settings.fields.db'), key: 'DB_PATH', placeholder: './data/ani-go.db' },
        { label: t('settings.fields.media'), key: 'TV_BASE_PATH', placeholder: defaultMediaPaths.anime },
        { label: t('settings.fields.movieMedia'), key: 'MOVIE_BASE_PATH', placeholder: defaultMediaPaths.movie },
        { label: t('settings.fields.ovaMedia'), key: 'OVA_BASE_PATH', placeholder: './TV/Media/OVA' },
        { label: t('settings.fields.hardlink'), key: 'USE_HARDLINK', placeholder: 'false', type: 'switch', hint: t('settings.p10.hintHardlink') },
        { label: t('settings.fields.tvTemplate'), key: 'TV_TEMPLATE', placeholder: '{title_cn} ({year})/Season {season}/{title_en} S{season:02}E{ep:02}{ext}' },
        { label: t('settings.fields.movieTemplate'), key: 'MOVIE_TEMPLATE', placeholder: '{title_cn} ({year})/{title_en}{ext}' },
        { label: t('settings.fields.otherTemplate'), key: 'OTHER_TEMPLATE', placeholder: '{title_cn}{year}/Specials/{title_en} S00E{ep:02}{ext}' },
      ]
    }
  ],
  downloader: [
    {
      title: t('settings.sections.engine'),
      desc: t('settings.sections.engineDesc'),
      fields: [
        {
          label: t('settings.fields.activeDownloader'), key: 'DEFAULT_DOWNLOADER', placeholder: 'qbittorrent', type: 'select', testDownloader: 'current',
          selectOptions: [
            { label: t('settings.options.qbRecommend'), value: 'qbittorrent' },
            { label: t('settings.options.transmission'), value: 'transmission' },
            { label: t('settings.options.aria2'), value: 'aria2' },
          ]
        }
      ]
    },
    {
      title: t('settings.sections.qb'),
      desc: t('settings.sections.qbDesc'),
      fields: [
        { label: t('settings.fields.qbHost'), key: 'QB_HOST', placeholder: 'http://localhost:8081', testDownloader: 'qbittorrent' },
        { label: t('settings.fields.qbCategory'), key: 'QB_CATEGORY', placeholder: 'ani-go' },
        { label: t('settings.fields.qbUser'), key: 'QB_USER', placeholder: 'admin' },
        { label: t('settings.fields.qbPass'), key: 'QB_PASS', placeholder: '••••••••', type: 'password' },
      ]
    },
    {
      title: t('settings.sections.tr'),
      desc: t('settings.sections.trDesc'),
      fields: [
        { label: t('settings.fields.trHost'), key: 'TR_HOST', placeholder: 'http://localhost:9091', testDownloader: 'transmission' },
        { label: t('settings.fields.trUser'), key: 'TR_USER', placeholder: 'Username' },
        { label: t('settings.fields.trPass'), key: 'TR_PASS', placeholder: '••••••••', type: 'password' },
      ]
    },
    {
      title: t('settings.sections.aria2'),
      desc: t('settings.sections.aria2Desc'),
      fields: [
        { label: t('settings.fields.aria2Host'), key: 'ARIA2_HOST', placeholder: 'http://localhost:6800/jsonrpc', testDownloader: 'aria2' },
        { label: t('settings.fields.aria2Secret'), key: 'ARIA2_SECRET', placeholder: 'Secret Token', type: 'password' },
      ]
    },
    {
      title: t('settings.sections.seedCleanup'),
      desc: t('settings.sections.seedCleanupDesc'),
      fields: [
        { label: t('settings.fields.seedCleanupEnabled'), key: 'SEED_CLEANUP_ENABLED', placeholder: 'false', type: 'switch' },
        { label: t('settings.fields.seedCleanupInterval'), key: 'SEED_CLEANUP_INTERVAL', placeholder: '1h' },
        { label: t('settings.fields.seedCleanupMinRatio'), key: 'SEED_CLEANUP_MIN_RATIO', placeholder: '1.0' },
        { label: t('settings.fields.seedCleanupMinSeedTime'), key: 'SEED_CLEANUP_MIN_SEED_TIME', placeholder: '48h' },
      ]
    },
    {
      title: t('settings.sections.diskGuard'),
      desc: t('settings.sections.diskGuardDesc'),
      fields: [
        { label: t('settings.fields.diskMinFreeGb'), key: 'DISK_MIN_FREE_GB', placeholder: '5.0' },
      ]
    }
  ],
  sources: [
    {
      title: t('settings.sections.sourcesAcgrip'),
      desc: t('settings.sections.sourcesAcgripDesc'),
      fields: [
        { label: t('settings.fields.acgripEnabled'), key: 'ACGRIP_ENABLED', placeholder: 'false', type: 'switch', hint: t('settings.p10.hintAcgrip') },
        { label: t('settings.fields.acgripDomain'), key: 'ACGRIP_DOMAIN', placeholder: 'acg.rip' },
      ]
    },
    {
      title: t('settings.sections.sourcesNyaa'),
      desc: t('settings.sections.sourcesNyaaDesc'),
      fields: [
        { label: t('settings.fields.nyaaEnabled'), key: 'NYAA_ENABLED', placeholder: 'false', type: 'switch', hint: t('settings.p10.hintNyaa') },
        { label: t('settings.fields.nyaaDomain'), key: 'NYAA_DOMAIN', placeholder: 'nyaa.si' },
      ]
    },
    {
      title: t('settings.sections.sourcesTosho'),
      desc: t('settings.sections.sourcesToshoDesc'),
      fields: [
        { label: t('settings.fields.toshoEnabled'), key: 'ANIMETOSHO_ENABLED', placeholder: 'false', type: 'switch', hint: t('settings.p10.hintTosho') },
        { label: t('settings.fields.toshoDomain'), key: 'ANIMETOSHO_DOMAIN', placeholder: 'animetosho.org' },
      ]
    }
  ],
  mikan: [
    {
      title: t('settings.sections.mikanSync'),
      desc: t('settings.sections.mikanSyncDesc'),
      fields: [
        { label: t('settings.fields.mikanRss'), key: 'MIKAN_RSS_URL', placeholder: 'https://mikanani.me/RSS/MyBangumi?token=***' },
        {
          label: t('settings.fields.mikanRssMode'), key: 'MIKAN_RSS_MODE', placeholder: 'personal', type: 'select',
          selectOptions: [
            { label: t('settings.options.rssPersonal'), value: 'personal' },
            { label: t('settings.options.rssClassic'), value: 'classic' },
          ]
        },
        { label: t('settings.fields.mikanDomain'), key: 'MIKAN_DOMAIN', placeholder: 'mikanani.me' },
        { label: t('settings.fields.mikanProxy'), key: 'MIKAN_PROXY_DOMAIN', placeholder: 'mikanani.me' },
        { label: t('settings.fields.mikanMirrors'), key: 'MIKAN_MIRROR_DOMAINS', placeholder: 'mikanani.me,mikanime.tv' },
      ]
    }
  ],
  bangumi: [
    {
      title: t('settings.sections.metadataPrimary'),
      desc: t('settings.sections.metadataPrimaryDesc'),
      fields: [
        {
          label: t('settings.fields.metadataPrimary'), key: 'METADATA_PRIMARY', placeholder: 'bangumi', type: 'select',
          selectOptions: [
            { label: 'Bangumi (bgm.tv)', value: 'bangumi' },
            { label: 'TMDB (The Movie Database)', value: 'tmdb' },
          ]
        }
      ]
    },
    {
      title: t('settings.sections.tmdbMeta'),
      desc: t('settings.sections.tmdbMetaDesc'),
      fields: [
        { label: t('settings.fields.tmdbApiKey'), key: 'TMDB_API_KEY', placeholder: '32-char API Key / v3 Read Token', type: 'password', hint: t('settings.p10.hintTmdbApiKeyFallback') },
        { label: t('settings.fields.tmdbMirrors'), key: 'TMDB_MIRROR_DOMAINS', placeholder: 'api.themoviedb.org,api.tmdb.org' },
        { label: t('settings.fields.tmdbLanguage'), key: 'TMDB_LANGUAGE', placeholder: 'zh-CN' },
      ]
    },
    {
      title: t('settings.sections.bangumiOAuth'),
      desc: t('settings.sections.bangumiOAuthDesc'),
      fields: [
        { label: t('settings.fields.bangumiClientId'), key: 'BANGUMI_CLIENT_ID', placeholder: 'bgm... (Client ID)' },
        { label: t('settings.fields.bangumiClientSecret'), key: 'BANGUMI_CLIENT_SECRET', placeholder: 'Client Secret', type: 'password' },
      ]
    },
    {
      title: t('settings.sections.bangumiSync'),
      desc: t('settings.sections.bangumiSyncDesc'),
      fields: [
        { label: t('settings.fields.bangumiUsername'), key: 'BGMTV_USERNAME', placeholder: 'Bangumi username' },
        { label: t('settings.fields.bangumiToken'), key: 'BGMTV_USER_TOKEN', placeholder: 'Bearer Token', type: 'password' },
        { label: t('settings.fields.bangumiSyncInterval'), key: 'BGMTV_SYNC_INTERVAL', placeholder: '6h' },
        { label: t('settings.fields.bangumiDomain'), key: 'BGMTV_DOMAIN', placeholder: 'api.bgm.tv' },
        { label: t('settings.fields.bangumiMirrors'), key: 'BGMTV_MIRROR_DOMAINS', placeholder: 'api.bgm.tv,api.bangumi.tv,api.chii.in' },
      ]
    }
  ],
  ai: [
    {
      title: t('settings.sections.aiModel'),
      desc: t('settings.sections.aiModelDesc'),
      fields: [
        {
          label: t('settings.fields.aiProtocol'), key: 'AI_PROTOCOL', placeholder: 'openai', type: 'select',
          selectOptions: [
            { label: t('settings.options.aiOpenai'), value: 'openai' },
            { label: t('settings.options.aiGoogle'), value: 'google' },
            { label: t('settings.options.aiAnthropic'), value: 'anthropic' },
            { label: t('settings.options.aiOllama'), value: 'ollama' },
          ]
        },
        { label: t('settings.fields.aiEndpoint'), key: 'AI_ENDPOINT', placeholder: 'https://api.openai.com/v1' },
        { label: t('settings.fields.aiKey'), key: 'AI_API_KEY', placeholder: 'sk-...', type: 'password' },
        { label: t('settings.fields.aiModel'), key: 'AI_MODEL', placeholder: 'gpt-4o-mini / deepseek-chat' },
        { label: t('settings.fields.aiSmartSearch'), key: 'AI_SMART_SEARCH', placeholder: 'false', type: 'switch', hint: t('settings.p10.hintAiSmartSearch') },
        { label: t('settings.fields.aiAutoDisambiguate'), key: 'AI_AUTO_DISAMBIGUATE', placeholder: 'false', type: 'switch', hint: t('settings.p10.hintAiAutoDisambiguate') },
        { label: t('settings.fields.aiDailyQuota'), key: 'AI_DAILY_QUOTA_LIMIT', placeholder: '30' },
      ]
    }
  ],
  notify: [
    {
      title: t('settings.sections.notifyTg'),
      desc: t('settings.sections.notifyTgDesc'),
      fields: [
        { label: t('settings.fields.tgToken'), key: 'TELEGRAM_BOT_TOKEN', placeholder: '123456:ABC...', type: 'password', testChannel: 'Telegram' },
        { label: t('settings.fields.tgChatId'), key: 'TELEGRAM_CHAT_ID', placeholder: '123456789' },
      ]
    },
    {
      title: t('settings.sections.notifyWebhook'),
      desc: t('settings.sections.notifyWebhookDesc'),
      fields: [
        { label: t('settings.fields.dingtalkWebhook'), key: 'DINGTALK_WEBHOOK', placeholder: 'https://oapi.dingtalk.com/...', type: 'password', testChannel: 'DingTalk' },
        { label: t('settings.fields.dingtalkSecret'), key: 'DINGTALK_SECRET', placeholder: 'SEC...', type: 'password' },
        { label: t('settings.fields.wecomWebhook'), key: 'WECOM_WEBHOOK', placeholder: 'https://qyapi.weixin.qq.com/...', type: 'password', testChannel: 'WeCom' },
        { label: t('settings.fields.feishuWebhook'), key: 'FEISHU_WEBHOOK', placeholder: 'https://open.feishu.cn/...', type: 'password', testChannel: 'Feishu' },
      ]
    },
    {
      title: t('settings.sections.notifyQQ'),
      desc: t('settings.sections.notifyQQDesc'),
      fields: [
        { label: t('settings.fields.qqHost'), key: 'ONEBOT_HOST', placeholder: 'http://localhost:5700', testChannel: 'OneBot' },
        { label: t('settings.fields.qqToken'), key: 'ONEBOT_TOKEN', placeholder: 'Access Token', type: 'password' },
        { label: t('settings.fields.qqUserId'), key: 'ONEBOT_USER_ID', placeholder: '10001' },
        { label: t('settings.fields.qqGroupId'), key: 'ONEBOT_GROUP_ID', placeholder: '20002' },
      ]
    },
    {
      title: t('settings.sections.notifyBark'),
      desc: t('settings.sections.notifyBarkDesc'),
      fields: [
        { label: t('settings.fields.barkKey'), key: 'BARK_DEVICE_KEY', placeholder: 'Bark Device Key', type: 'password', testChannel: 'Bark' },
        { label: t('settings.fields.barkServer'), key: 'BARK_SERVER_URL', placeholder: 'https://api.day.app' },
      ]
    },
    {
      title: t('settings.sections.notifyServerChan'),
      desc: t('settings.sections.notifyServerChanDesc'),
      fields: [
        { label: t('settings.fields.serverChanKey'), key: 'SERVERCHAN_KEY', placeholder: 'SCT...', type: 'password', testChannel: 'ServerChan' },
      ]
    },
    {
      title: t('settings.sections.notifyDiscord'),
      desc: t('settings.sections.notifyDiscordDesc'),
      fields: [
        { label: t('settings.fields.discordWebhook'), key: 'DISCORD_WEBHOOK', placeholder: 'https://discord.com/api/webhooks/...', type: 'password', testChannel: 'Discord' },
      ]
    },
    {
      title: t('settings.sections.notifySlack'),
      desc: t('settings.sections.notifySlackDesc'),
      fields: [
        { label: t('settings.fields.slackWebhook'), key: 'SLACK_WEBHOOK', placeholder: 'https://hooks.slack.com/services/...', type: 'password', testChannel: 'Slack' },
      ]
    },
    {
      title: t('settings.sections.notifyGotify'),
      desc: t('settings.sections.notifyGotifyDesc'),
      fields: [
        { label: t('settings.fields.gotifyUrl'), key: 'GOTIFY_URL', placeholder: 'https://gotify.example.com', testChannel: 'Gotify' },
        { label: t('settings.fields.gotifyToken'), key: 'GOTIFY_TOKEN', placeholder: 'Application Token', type: 'password' },
      ]
    },
    {
      title: t('settings.sections.notifyNtfy'),
      desc: t('settings.sections.notifyNtfyDesc'),
      fields: [
        { label: t('settings.fields.ntfyUrl'), key: 'NTFY_URL', placeholder: 'https://ntfy.sh', testChannel: 'Ntfy' },
        { label: t('settings.fields.ntfyTopic'), key: 'NTFY_TOPIC', placeholder: 'my-anime-topic' },
      ]
    },
    {
      title: t('settings.sections.notifyPushover'),
      desc: t('settings.sections.notifyPushoverDesc'),
      fields: [
        { label: t('settings.fields.pushoverToken'), key: 'PUSHOVER_TOKEN', placeholder: 'Application Token', type: 'password', testChannel: 'Pushover' },
        { label: t('settings.fields.pushoverUser'), key: 'PUSHOVER_USER', placeholder: 'User Key' },
      ]
    },
    {
      title: t('settings.sections.notifyEmail'),
      desc: t('settings.sections.notifyEmailDesc'),
      fields: [
        { label: t('settings.fields.smtpHost'), key: 'EMAIL_SMTP_HOST', placeholder: 'smtp.example.com', testChannel: 'Email' },
        { label: t('settings.fields.smtpPort'), key: 'EMAIL_SMTP_PORT', placeholder: '465 / 587' },
        { label: t('settings.fields.smtpUser'), key: 'EMAIL_SMTP_USER', placeholder: 'user@example.com' },
        { label: t('settings.fields.smtpPass'), key: 'EMAIL_SMTP_PASS', placeholder: '••••••••', type: 'password' },
        { label: t('settings.fields.smtpFrom'), key: 'EMAIL_SMTP_FROM', placeholder: t('settings.p10.placeholderSmtpFrom') },
        { label: t('settings.fields.smtpTo'), key: 'EMAIL_SMTP_TO', placeholder: t('settings.p10.placeholderSmtpTo') },
      ]
    },
    {
      title: t('settings.sections.notifyMatrix'),
      desc: t('settings.sections.notifyMatrixDesc'),
      fields: [
        { label: t('settings.fields.matrixHomeserver'), key: 'MATRIX_HOMESERVER', placeholder: 'https://matrix.org', testChannel: 'Matrix' },
        { label: t('settings.fields.matrixToken'), key: 'MATRIX_TOKEN', placeholder: 'syt_...', type: 'password' },
        { label: t('settings.fields.matrixRoomId'), key: 'MATRIX_ROOM_ID', placeholder: '!abc123:matrix.org' },
      ]
    },
    {
      title: t('settings.sections.notifyLine'),
      desc: t('settings.sections.notifyLineDesc'),
      fields: [
        { label: t('settings.fields.lineChannelToken'), key: 'LINE_CHANNEL_TOKEN', placeholder: 'Channel Access Token', type: 'password', testChannel: 'LINE' },
        { label: t('settings.fields.lineUserId'), key: 'LINE_USER_ID', placeholder: 'U1234567890abcdef...' },
      ]
    },
    {
      title: t('settings.sections.notifyWhatsapp'),
      desc: t('settings.sections.notifyWhatsappDesc'),
      fields: [
        { label: t('settings.fields.whatsappPhoneId'), key: 'WHATSAPP_PHONE_ID', placeholder: '123456789012345', testChannel: 'WhatsApp' },
        { label: t('settings.fields.whatsappToken'), key: 'WHATSAPP_TOKEN', placeholder: 'EAAB...', type: 'password' },
        { label: t('settings.fields.whatsappTo'), key: 'WHATSAPP_TO', placeholder: '8613800138000' },
      ]
    },
    {
      title: t('settings.sections.notifySignal'),
      desc: t('settings.sections.notifySignalDesc'),
      fields: [
        { label: t('settings.fields.signalApiUrl'), key: 'SIGNAL_API_URL', placeholder: 'http://localhost:8080', testChannel: 'Signal' },
        { label: t('settings.fields.signalSender'), key: 'SIGNAL_SENDER', placeholder: '+8613800138000' },
        { label: t('settings.fields.signalRecipients'), key: 'SIGNAL_RECIPIENTS', placeholder: '+8613800138000' },
      ]
    },
    {
      title: t('settings.sections.notifyWechat'),
      desc: t('settings.sections.notifyWechatDesc'),
      fields: [
        { label: t('settings.fields.wechatAppId'), key: 'WECHAT_APP_ID', placeholder: 'wx1234567890abcdef', testChannel: 'WeChat' },
        { label: t('settings.fields.wechatAppSecret'), key: 'WECHAT_APP_SECRET', placeholder: 'abcdef1234567890...', type: 'password' },
        { label: t('settings.fields.wechatUserId'), key: 'WECHAT_USER_ID', placeholder: 'oAbc123_xyz...' },
        { label: t('settings.fields.wechatTemplateId'), key: 'WECHAT_TEMPLATE_ID', placeholder: 'ngqIpbwh8bUfcSsXYZ...' },
      ]
    },
  ],
  scheduler: [
    {
      title: t('settings.sections.schedulerCycle'),
      desc: t('settings.sections.schedulerCycleDesc'),
      fields: [
        { label: t('settings.fields.rssInterval'), key: 'RSS_INTERVAL', placeholder: '15m' },
        { label: t('settings.fields.organizerInterval'), key: 'ORGANIZER_INTERVAL', placeholder: '2m' },
        { label: t('settings.fields.supplementInterval'), key: 'SUPPLEMENT_INTERVAL', placeholder: '12h' },
        { label: t('settings.fields.seedCleanupInterval'), key: 'SEED_CLEANUP_INTERVAL', placeholder: '1h' },
        { label: t('settings.fields.seedCleanupMinSeedTime'), key: 'SEED_CLEANUP_MIN_SEED_TIME', placeholder: '48h' },
        { label: t('settings.fields.seedCleanupMinRatio'), key: 'SEED_CLEANUP_MIN_RATIO', placeholder: '1.0' },
      ]
    }
  ],
  backup: [
    {
      title: t('settings.sections.backupCron'),
      desc: t('settings.sections.backupCronDesc'),
      fields: [
        { label: t('settings.fields.backupPath'), key: 'BACKUP_PATH', placeholder: './data/backups' },
        { label: t('settings.fields.backupCron'), key: 'BACKUP_CRON', placeholder: '0 0 * * *' },
        { label: t('settings.fields.backupKeepCount'), key: 'BACKUP_KEEP_COUNT', placeholder: '7' },
      ]
    }
  ],
}))

const allFields = computed(() => {
  const m: Record<string, FieldDef> = {}
  for (const sections of Object.values(sectionsByTab.value)) {
    for (const section of sections) {
      for (const f of section.fields) m[f.key] = f
    }
  }
  m['USER_AVATAR_URL'] = { label: t('settings.p10.fieldAvatar'), key: 'USER_AVATAR_URL', placeholder: '' }
  m['AUTO_CHECK_UPDATE'] = { label: t('settings.p10.fieldAutoCheckUpdate'), key: 'AUTO_CHECK_UPDATE', placeholder: '' }
  return m
})

const currentTabSections = computed<SectionDef[]>(() => {
  if (activeTab.value === 'notify' && !isPluginActive('extended-notifiers')) {
    return []
  }
  return sectionsByTab.value[activeTab.value] || []
})

watch(() => isPluginActive('extended-notifiers'), (active) => {
  if (!active && activeTab.value === 'notify') {
    activeTab.value = 'plugins'
  }
})



function getVal(key: string): string {
  return settings.value[key] || ''
}

function setVal(key: string, val: string) {
  settings.value[key] = val
}

const configuredSensitiveKeys = ref<Set<string>>(new Set())

function isConfigured(key: string): boolean {
  const val = settings.value[key]
  const field = allFields.value[key]
  if (field?.type === 'password') {
    return (val !== undefined && val.length > 0) || configuredSensitiveKeys.value.has(key)
  }
  return val !== undefined && val.length > 0
}

function isSwitchEnabled(key: string): boolean {
  return settings.value[key] === 'true'
}

function toggleSwitch(key: string) {
  setVal(key, isSwitchEnabled(key) ? 'false' : 'true')
}

function togglePassword(key: string) {
  if (showPasswords.value.has(key)) showPasswords.value.delete(key)
  else showPasswords.value.add(key)
}

function inputType(field: FieldDef): string {
  if (field.type !== 'password') return 'text'
  return showPasswords.value.has(field.key) ? 'text' : 'password'
}

function selectValue(field: FieldDef): string {
  return getVal(field.key) || field.placeholder || field.selectOptions?.[0]?.value || ''
}



// 自定义正则配置与测试
const customRegexList = ref<string[]>(Array(10).fill(''))
let savedRegex: string[] = Array(10).fill('')
const savedRegexVersion = ref(0)
let regexRead = 0
const customRegexCompiled = ref<string[]>([])
const customRegexLoading = ref(false)
const customRegexError = ref('')
const customRegexSaved = ref(false)
const regexTestTitle = ref('')
const regexTestResult = ref<any>(null)
const regexTesting = ref(false)
const regexTestStale = ref(false)

watch(regexTestTitle, (next) => {
  if (regexTestResult.value !== null) {
    regexTestResult.value = null
    regexTestStale.value = next.trim().length > 0
  } else if (!next.trim()) {
    regexTestStale.value = false
  }
})

watch(customRegexList, () => {
  if (regexTestResult.value !== null) {
    regexTestResult.value = null
    regexTestStale.value = regexTestTitle.value.trim().length > 0
  }
}, { deep: true })

async function fetchCustomRegex() {
  if (savingSettings.value || customRegexLoading.value) return
  const sequence = ++regexRead
  customRegexError.value = ''
  try {
    const { data } = await request.get('/settings/custom-regex')
    if (sequence !== regexRead) return
    if (data.patterns && Array.isArray(data.patterns)) {
      const list = Array(10).fill('')
      for (let i = 0; i < 10; i++) {
        list[i] = data.patterns[i] || ''
      }
      customRegexList.value = list.map((value, i) => customRegexList.value[i] === savedRegex[i] ? value : customRegexList.value[i])
      savedRegex = list
      savedRegexVersion.value++
    }
    customRegexCompiled.value = Array.isArray(data?.compiled) ? data.compiled : []
  } catch (e: any) {
    if (sequence !== regexRead) return
    const msg = e?.response?.data?.error || t('settings.p10.fetchRegexFailed')
    customRegexError.value = msg
    console.error('获取自定义正则失败', e)
    window.showToast?.(msg, 'error')
  }
}

function changedRegexSettings(): Record<string, string> {
  const updates: Record<string, string> = {}
  for (let i = 0; i < savedRegex.length; i++) {
    const value = customRegexList.value[i] || ''
    if (value !== savedRegex[i]) updates[`custom_regex_${i}`] = value
  }
  return updates
}

const hasUnsavedRegexChanges = computed(() => {
  void savedRegexVersion.value
  return Object.keys(changedRegexSettings()).length > 0
})

function rememberSavedRegex(changes: Record<string, string>) {
  for (let i = 0; i < savedRegex.length; i++) {
    const key = `custom_regex_${i}`
    if (key in changes) savedRegex[i] = changes[key]
  }
  savedRegexVersion.value++
}

function extractRegexError(payload: any): string {
  if (!payload || typeof payload !== 'object') return ''
  const base = typeof payload.error === 'string' && payload.error.trim()
    ? payload.error.trim()
    : (typeof payload.message === 'string' && payload.message.trim() ? payload.message.trim() : '')
  if (Array.isArray(payload.invalid_slots) && payload.invalid_slots.length > 0) {
    const slots = payload.invalid_slots.join(', ')
    return base ? `${base} (${slots})` : t('settings.p10.saveRegexFailed') + ` (${slots})`
  }
  return base
}

async function saveCustomRegex() {
  if (savingSettings.value || customRegexLoading.value) return
  ++regexRead
  customRegexLoading.value = true
  customRegexSaved.value = false
  error.value = ''
  try {
    const updates = changedRegexSettings()
    if (Object.keys(updates).length) {
      const putRes = await request.put('/settings', { settings: updates })
      if (putRes?.data?.error || putRes?.data?.success === false) {
        const msg = extractRegexError(putRes.data) || t('settings.p10.saveRegexFailed')
        error.value = msg
        window.showToast?.(msg, 'error')
        return
      }
      rememberSavedRegex(updates)
    }
    const { data } = await request.post('/settings/custom-regex/reload')
    if (data?.error || data?.success === false) {
      const msg = extractRegexError(data) || t('settings.p10.saveRegexFailed')
      error.value = msg
      window.showToast?.(msg, 'error')
      return
    }
    customRegexCompiled.value = Array.isArray(data?.compiled) ? data.compiled : []
    customRegexSaved.value = true
    if (regexTestResult.value !== null) {
      regexTestResult.value = null
      regexTestStale.value = regexTestTitle.value.trim().length > 0
    }
    window.showToast?.(t('settings.updateSuccess'), 'success')
    setTimeout(() => { customRegexSaved.value = false }, 3000)
  } catch (e: any) {
    customRegexSaved.value = false
    const msg = extractRegexError(e?.response?.data) || t('settings.p10.saveRegexFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    customRegexLoading.value = false
  }
}

async function runRegexTest() {
  if (!regexTestTitle.value.trim()) return
  if (Object.keys(changedRegexSettings()).length > 0) {
    window.showToast?.(t('settings.p10.regexUnsavedHint'), 'info')
  }
  regexTesting.value = true
  regexTestResult.value = null
  regexTestStale.value = false
  try {
    const { data } = await request.post('/settings/custom-regex/test', {
      title: regexTestTitle.value.trim()
    })
    regexTestResult.value = data
  } catch (e: any) {
    const msg = e.response?.data?.error || t('settings.p10.testParseFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    regexTesting.value = false
  }
}

// RSS 实时源解析探针
const rssInspectUrl = ref('')
const rssInspectLoading = ref(false)
const rssInspectResult = ref<any>(null)
const rssInspectError = ref('')

async function runRSSInspect() {
  const url = rssInspectUrl.value.trim()
  if (!url) {
    rssInspectError.value = t('settings.p10.enterValidRssUrl')
    return
  }
  rssInspectLoading.value = true
  rssInspectError.value = ''
  rssInspectResult.value = null
  try {
    const { data } = await request.post('/rss/preview', { url }, { timeout: 18000 })
    if (data.success) rssInspectResult.value = data
    else rssInspectError.value = data.error || t('settings.p10.parseFailed')
  } catch (e: any) {
    rssInspectError.value = e.response?.data?.error || t('settings.p10.rssFetchFailed')
  } finally {
    rssInspectLoading.value = false
  }
}

function fillMikanRSS() {
  const mikanUrl = getVal('MIKAN_RSS_URL')
  if (mikanUrl) rssInspectUrl.value = mikanUrl
  else window.showToast?.(t('settings.p10.mikanRssUnconfigured'), 'info')
}

async function fetchSettings(force = false) {
  if (savingSettings.value) return
  const sequence = ++settingsRead
  if (!settingsReady.value) loading.value = true
  try {
    const { data } = await request.get('/settings')
    if (sequence !== settingsRead) return
    const incoming = { ...data } as Record<string, string>
    incoming.AUTO_CHECK_UPDATE ??= localStorage.getItem('ani-go-auto-update') !== 'false' ? 'true' : 'false'
    const nextConfigured = new Set<string>()
    for (const key of Object.keys(incoming)) {
      if (allFields.value[key]?.type === 'password') {
        nextConfigured.add(key)
      }
    }
    configuredSensitiveKeys.value = nextConfigured
    const next = { ...incoming }
    if (!force) {
      for (const [key, value] of Object.entries(settings.value)) {
        if (value !== savedSettings[key]) next[key] = value
      }
    }
    savedSettings = incoming
    settings.value = next
    settingsReady.value = true
  } catch (e: any) {
    if (sequence === settingsRead) error.value = e.response?.data?.error || t('settings.p10.loadSettingsFailed')
  } finally {
    if (sequence === settingsRead) loading.value = false
  }
}

async function saveAll() {
  if (!settingsReady.value || savingSettings.value || customRegexLoading.value) return
  savingSettings.value = true
  ++settingsRead
  ++regexRead
  error.value = ''
  saved.value = false
  const changed: Record<string, string> = {}
  for (const key of Object.keys(allFields.value)) {
    const val = settings.value[key]
    const field = allFields.value[key]
    if (field.type === 'password' && (val === '' || val === undefined)) continue
    if (val !== undefined && val !== (savedSettings[key] ?? '')) {
      changed[key] = val
    }
  }
  const regexUpdates = changedRegexSettings()
  Object.assign(changed, regexUpdates)
  try {
    let bgmToastMsg = ''
    let bgmToastType: 'success' | 'error' | 'info' = 'success'
    if (Object.keys(changed).length) {
      const { data } = await request.put('/settings', { settings: changed })
      Object.assign(savedSettings, changed)
      for (const [key, val] of Object.entries(changed)) {
        if (allFields.value[key]?.type === 'password') {
          if (val.trim() === '') configuredSensitiveKeys.value.delete(key)
          else configuredSensitiveKeys.value.add(key)
        }
      }
      rememberSavedRegex(regexUpdates)
      if ('BGMTV_USER_TOKEN' in changed || 'BGMTV_MIRROR_DOMAINS' in changed || 'BGMTV_DOMAIN' in changed) {
        bgmGuardRefreshTick.value++
      }
      if ('BGMTV_USER_TOKEN' in changed) {
        if (changed.BGMTV_USER_TOKEN.trim() === '') {
          settings.value.BGMTV_USER_TOKEN = ''
          savedSettings.BGMTV_USER_TOKEN = ''
          bgmToastMsg = t('settings.p10.bgmTokenCleared')
          bgmToastType = 'info'
        } else if (data?.bgm_token_status?.status === 'invalid' || data?.bgm_token_status?.last_error) {
          bgmToastMsg = data.bgm_token_status.last_error || t('settings.p10.bgmTokenSaved')
          bgmToastType = 'error'
        } else {
          bgmToastMsg = t('settings.p10.bgmTokenSaved')
        }
      }
    }
    saved.value = true
    window.showToast?.(bgmToastMsg || t('settings.updateSuccess'), bgmToastType)
    setTimeout(() => { saved.value = false }, 2500)
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.saveSettingsFailed')
    window.showToast?.(error.value, 'error')
  } finally {
    savingSettings.value = false
  }
  if (saved.value && Object.keys(regexUpdates).length) void fetchCustomRegex()
}



async function testMirrors() {
  const bucket = mirrorDomainKey()
  mirrorTestingByTab.value[bucket] = true
  mirrorResultsByTab.value[bucket] = []
  try {
    const endpoint = bucket === 'bangumi' ? '/bgm/test-mirrors' : '/mikan/test-mirrors'
    const { data } = await request.post(endpoint, {}, { timeout: 15000 })
    mirrorResultsByTab.value[bucket] = Array.isArray(data) ? data : []
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.p10.speedTestFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  } finally {
    mirrorTestingByTab.value[bucket] = false
  }
}

async function selectMirror(domain: string) {
  const bucket = mirrorDomainKey()
  try {
    const isBgm = bucket === 'bangumi'
    const endpoint = isBgm ? '/bgm/select-mirror' : '/mikan/select-mirror'
    const key = isBgm ? 'BGMTV_DOMAIN' : 'MIKAN_DOMAIN'
    await request.post(endpoint, { domain })
    setVal(key, domain)
    savedSettings[key] = domain
    selectedMirrorByTab.value[bucket] = domain
    window.showToast?.(t('settings.p10.switchedMirror', { domain }), 'success')
  } catch (e: any) {
    const msg = e?.response?.data?.error || t('settings.p10.switchMirrorFailed')
    error.value = msg
    window.showToast?.(msg, 'error')
  }
}

const testingDownloaderKey = ref<string | null>(null)
async function testDownloader(type: DownloaderType | 'current') {
  testingDownloaderKey.value = type
  try {
    let payload: { type: string } = { type: '' }
    if (type !== 'current') {
      const form = downloaderForms(settings.value)[type]
      if (type === 'aria2') form.secret = getVal('ARIA2_SECRET')
      else form.password = getVal(type === 'qbittorrent' ? 'QB_PASS' : 'TR_PASS')
      payload = downloaderProbe(type, form)
    }
    const { data } = await request.post('/downloader/test', payload)
    if (data.success) window.showToast?.(data.message || t('settings.p10.downloaderOk'), 'success')
    else window.showToast?.(data.error || t('settings.p10.downloaderFailed'), 'error')
  } catch (e: any) {
    window.showToast?.(e.response?.data?.error || t('settings.p10.downloaderTestFailed'), 'error')
  } finally {
    testingDownloaderKey.value = null
  }
}



function triggerAvatarSelect() {
  avatarFileInput.value?.click()
}

function isValidAvatarUrl(raw: string): boolean {
  const value = raw.trim()
  if (!value) return false
  return /^(?:\/|https?:\/\/|data:image\/)/i.test(value)
}

async function handleAvatarFileChange(e: Event) {
  const target = e.target as HTMLInputElement
  const file = target.files?.[0]
  if (!file) return

  avatarError.value = ''
  avatarSuccess.value = ''
  target.value = ''
  if (file.size > 5 * 1024 * 1024) {
    avatarError.value = t('settings.p10.avatarTooLarge')
    return
  }

  avatarUploading.value = true
  const formData = new FormData()
  formData.append('avatar', file)

  try {
    const { data } = await request.post('/user/avatar', formData, {
      headers: { 'Content-Type': 'multipart/form-data' }
    })
    if (data.avatar_url) {
      setVal('USER_AVATAR_URL', data.avatar_url)
      savedSettings['USER_AVATAR_URL'] = data.avatar_url
      avatarSuccess.value = t('settings.p10.avatarUploadSuccess')
      setTimeout(() => { avatarSuccess.value = '' }, 3000)
      window.dispatchEvent(new CustomEvent('avatar-updated', { detail: data.avatar_url }))
    }
  } catch (err: any) {
    avatarError.value = err?.response?.data?.error || t('settings.p10.avatarUploadFailed')
  } finally {
    avatarUploading.value = false
  }
}

async function saveAvatarUrl() {
  avatarError.value = ''
  avatarSuccess.value = ''
  const url = getVal('USER_AVATAR_URL').trim()
  if (!url) {
    avatarError.value = t('settings.p10.avatarUrlProtocolHint')
    return
  }
  if (!isValidAvatarUrl(url)) {
    avatarError.value = t('settings.p10.avatarUrlInvalid')
    return
  }
  try {
    await request.put('/settings', { settings: { USER_AVATAR_URL: url } })
    savedSettings['USER_AVATAR_URL'] = url
    avatarSuccess.value = t('settings.p10.avatarUrlApplied')
    setTimeout(() => { avatarSuccess.value = '' }, 3000)
    window.dispatchEvent(new CustomEvent('avatar-updated', { detail: url }))
  } catch (err: any) {
    avatarError.value = err?.response?.data?.error || t('settings.p10.avatarUrlSaveFailed')
  }
}

async function clearAvatar() {
  avatarError.value = ''
  avatarSuccess.value = ''
  try {
    await request.put('/settings', { settings: { USER_AVATAR_URL: '' } })
    setVal('USER_AVATAR_URL', '')
    savedSettings['USER_AVATAR_URL'] = ''
    window.dispatchEvent(new CustomEvent('avatar-updated', { detail: '' }))
    avatarSuccess.value = t('settings.p10.avatarResetSuccess')
    setTimeout(() => { avatarSuccess.value = '' }, 2500)
  } catch {
    avatarError.value = t('settings.p10.avatarResetFailed')
  }
}

async function changePassword() {
  passwordMsg.value = ''
  passwordError.value = ''
  if (newPassword.value.length < 6) { passwordError.value = t('settings.p10.passwordMinLength'); return }
  if (newPassword.value !== confirmPassword.value) { passwordError.value = t('settings.p10.passwordMismatch'); return }
  changingPassword.value = true
  try {
    await request.post('/user/change-password', { old_password: oldPassword.value, new_password: newPassword.value })
    passwordMsg.value = t('settings.p10.passwordChangeSuccess')
    oldPassword.value = ''; newPassword.value = ''; confirmPassword.value = ''
    useAuth().setToken(null)
    setTimeout(() => { router.push('/login') }, 1500)
  } catch (e: any) {
    passwordError.value = e?.response?.data?.error || t('settings.p10.changeFailed')
  } finally {
    changingPassword.value = false
  }
}

async function triggerManualCheckUpdate() {
  checkingUpdate.value = true
  manualCheckMsg.value = ''
  manualCheckResult.value = ''
  try {
    const res = await checkGitHubUpdate(true)
    if (res?.hasUpdate) {
      manualCheckResult.value = 'update'
      manualCheckMsgType.value = 'success'
      manualCheckMsg.value = t('settings.p10.newVersionFound', { version: res.latest })
    } else if (res?.error) {
      manualCheckResult.value = 'error'
      manualCheckMsgType.value = 'error'
      manualCheckMsg.value = t('settings.p10.checkUpdateFailedWithErr', { error: res.error })
    } else {
      manualCheckResult.value = 'latest'
      manualCheckMsgType.value = 'success'
      manualCheckMsg.value = currentVersion.value ? t('settings.p10.alreadyLatestWithVer', { version: currentVersion.value }) : t('settings.p10.alreadyLatest')
    }
  } catch (e: any) {
    manualCheckMsgType.value = 'error'
    manualCheckMsg.value = t('settings.p10.checkUpdateFailedWithErr', { error: e?.message || t('settings.p10.networkError') })
  } finally {
    checkingUpdate.value = false
  }
}

function toggleAutoCheckUpdate() {
  const next = getVal('AUTO_CHECK_UPDATE') !== 'false' ? 'false' : 'true'
  setVal('AUTO_CHECK_UPDATE', next)
  localStorage.setItem('ani-go-auto-update', next)
  window.showToast?.(next === 'true' ? t('settings.p10.autoCheckEnabled') : t('settings.p10.autoCheckDisabled'), 'info')
}



  return {
    savedSettings,
    savingSettings,
    settingsRead,
    settingsReady,
    loading,
    error,
    saved,
    showPasswords,
    mirrorTesting,
    mirrorResults,
    selectedMirror,
    mirrorTestingByTab,
    mirrorResultsByTab,
    selectedMirrorByTab,
    syncSelectedMirror,
    bgmGuardRefreshTick,
    avatarUploading,
    avatarFileInput,
    avatarError,
    avatarSuccess,
    oldPassword,
    newPassword,
    confirmPassword,
    changingPassword,
    passwordMsg,
    passwordError,
    latestVersion,
    hasNewVersion,
    checkGitHubUpdate,
    updating,
    triggerUpdate,
    canSelfUpdate,
    currentVersion,
    checkingUpdate,
    manualCheckMsg,
    manualCheckMsgType,
    manualCheckResult,
    sectionsByTab,
    allFields,
    currentTabSections,
    getVal,
    setVal,
    isConfigured,
    isSwitchEnabled,
    toggleSwitch,
    togglePassword,
    inputType,
    selectValue,
    customRegexList,
    savedRegex,
    regexRead,
    customRegexCompiled,
    customRegexLoading,
    customRegexError,
    customRegexSaved,
    regexTestTitle,
    regexTestResult,
    regexTesting,
    regexTestStale,
    rssInspectUrl,
    rssInspectResult,
    rssInspectLoading,
    rssInspectError,
    fetchCustomRegex,
    changedRegexSettings,
    hasUnsavedRegexChanges,
    rememberSavedRegex,
    saveCustomRegex,
    runRegexTest,
    runRSSInspect,
    fillMikanRSS,
    fetchSettings,
    saveAll,
    testMirrors,
    selectMirror,
    testingDownloaderKey,
    testDownloader,
    triggerAvatarSelect,
    isValidAvatarUrl,
    handleAvatarFileChange,
    saveAvatarUrl,
    clearAvatar,
    changePassword,
    triggerManualCheckUpdate,
    toggleAutoCheckUpdate,
  }
}


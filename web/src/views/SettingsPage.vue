<script setup lang="ts">
import { ref, onMounted, computed, watch, onUnmounted, reactive } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import request from '../utils/request'
import { downloaderForms, downloaderProbe, type DownloaderType } from '../utils/setupDownloader'
import ThemeAppearancePanel from '../components/v2/ThemeAppearancePanel.vue'
import NotificationCenterPanel from '../components/NotificationCenterPanel.vue'
import AutoWashPanel from '../components/AutoWashPanel.vue'
import MediaSyncCleanupPanel from '../components/MediaSyncCleanupPanel.vue'
import RemoteRelayPanel from '../components/RemoteRelayPanel.vue'
import CacheStatsCard from '../components/v2/CacheStatsCard.vue'
import SettingsMirrorsTab from '../components/settings/SettingsMirrorsTab.vue'
import SettingsAiTab from '../components/settings/SettingsAiTab.vue'
import SettingsCustomRegexTab from '../components/settings/SettingsCustomRegexTab.vue'
import SettingsNotifyTab from '../components/settings/SettingsNotifyTab.vue'
import SettingsPluginsTab from '../components/settings/SettingsPluginsTab.vue'
import SettingsBackupTab from '../components/settings/SettingsBackupTab.vue'
import SettingsLogsTab from '../components/settings/SettingsLogsTab.vue'
import SettingsAccountTab from '../components/settings/SettingsAccountTab.vue'
import {
  Check, Antenna, Download,
  Folder, Bell, BellRing, Cpu,
  Timer, Lock, FileText,
  Eye, EyeOff, RefreshCw,
  Database, Sparkles, Palette,
  Play, AlertCircle, Globe, X,
  Calendar,
  Link2, FolderCheck, Film, CloudDownload, Puzzle, SlidersHorizontal
} from 'lucide-vue-next'
import { currentVersion, useVersion } from '../composables/useVersion'

const { t } = useI18n()
const router = useRouter()
const route = useRoute()

const settings = ref<Record<string, string>>({})
let savedSettings: Record<string, string> = {}
const savingSettings = ref(false)
let settingsRead = 0
const settingsReady = ref(false)
const loading = ref(true)
const error = ref('')
const saved = ref(false)
const activeTab = ref(route.query.tab ? String(route.query.tab) : 'paths')
const showPasswords = ref<Set<string>>(new Set())

watch(() => route.query.tab, (nextTab) => {
  if (typeof nextTab === 'string' && nextTab) {
    activeTab.value = nextTab
  }
})

// 镜像测速
const mirrorTesting = ref(false)
const mirrorResults = ref<{ domain: string; latency_ms: number; ok: boolean }[]>([])
const selectedMirror = ref('')
const bgmGuardRefreshTick = ref(0)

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

// AI 模型列表
const modelLoading = ref(false)
const modelOptions = ref<{ label: string; value: string }[]>([])

// 备份管理
const backupLoading = ref(false)
const backupList = ref<{ name: string; size: number; mod_time: string }[]>([])
const creatingBackup = ref(false)
const restoringBackup = ref(false)
const deletingBackup = ref<string | null>(null)
const showBackupEpisodes = ref(false)

// 插件管理
const pluginLoading = ref(false)
const pluginList = ref<any[]>([])
const pluginListError = ref('')
const customPlugins = computed(() => pluginList.value.filter(p => !p.is_builtin))
let pluginListRequest = 0
const pendingPlugins = ref(new Set<string>())
const pluginSourceFilter = ref<'all' | 'official' | 'community'>('all')
const visiblePlugins = computed(() => pluginList.value.filter(plugin =>
  pluginSourceFilter.value === 'all' ||
  (plugin.origin === 'official' ? 'official' : 'community') === pluginSourceFilter.value
))
const showPluginModal = ref(false)
const pluginModalTab = ref<'webhook' | 'json'>('webhook')
const pluginForm = ref({
  id: '',
  name: '',
  description: '',
  version: '1.0.0',
  author: 'User',
  author_url: '',
  type: 'webhook',
  url: '',
  secret: '',
  events: ['download.completed', 'file.organized'] as string[]
})
const pluginJsonText = ref('')
const pluginJsonError = ref('')
const pluginSaving = ref(false)
const pluginFileReading = ref(false)
let pluginFileRequest = 0

const availablePluginEvents = [
  { id: 'subscription.added', label: 'subscriptionAdded' },
  { id: 'download.started', label: 'downloadStarted' },
  { id: 'download.completed', label: 'downloadCompleted' },
  { id: 'file.organized', label: 'fileOrganized' },
  { id: 'supplement.completed', label: 'supplementCompleted' },
  { id: 'download.failed', label: 'downloadFailed' },
]

// 日志管理
const logs = ref<string[]>([])
const logLoading = ref(false)
const logFilter = ref('')
const autoRefreshLogs = ref(false)
const autoScrollBottom = ref(true)
const logContainerRef = ref<HTMLElement | null>(null)
let logTimer: any = null

const logLevels = [
  { key: 'all', label: t('settings.p10.logLevelAll') },
  { key: 'error', label: t('settings.p10.logLevelError') },
  { key: 'warn', label: t('settings.p10.logLevelWarn') },
  { key: 'info', label: t('settings.p10.logLevelInfo') },
  { key: 'plugin', label: t('settings.p10.logLevelPlugin') }
]
const currentLogLevel = ref('all')

const filteredLogs = computed(() => {
  let list = Array.isArray(logs.value) ? logs.value : []
  if (currentLogLevel.value === 'error') {
    list = list.filter(l => typeof l === 'string' && (l.includes('❌') || l.includes('ERROR') || l.includes('error') || l.includes('failed')))
  } else if (currentLogLevel.value === 'warn') {
    list = list.filter(l => typeof l === 'string' && (l.includes('⚠️') || l.includes('WARN') || l.includes('warn')))
  } else if (currentLogLevel.value === 'info') {
    list = list.filter(l => typeof l === 'string' && (l.includes('✅') || l.includes('ℹ️') || l.includes('SUCCESS') || l.includes('success')))
  } else if (currentLogLevel.value === 'plugin') {
    list = list.filter(l => typeof l === 'string' && (l.includes('🔗') || l.includes('🚀') || l.includes('插件') || l.includes('plugin')))
  }
  if (!logFilter.value.trim()) return list
  const q = logFilter.value.toLowerCase()
  return list.filter(l => typeof l === 'string' && l.toLowerCase().includes(q))
})

function pluginRunning(plugin: { enabled: boolean; status?: string }) {
  return plugin.enabled && (!plugin.status || plugin.status === 'active')
}

function isPluginActive(id: string): boolean {
  const p = pluginList.value.find(item => item.id === id)
  return p ? pluginRunning(p) : false
}

function pluginIconComponent(icon?: string) {
  switch (icon) {
    case 'Link':
      return Link2
    case 'FolderCheck':
      return FolderCheck
    case 'Calendar':
      return Calendar
    case 'Database':
      return Database
    case 'Bell':
      return Bell
    case 'Film':
      return Film
    case 'CloudDownload':
      return CloudDownload
    default:
      return Puzzle
  }
}

const tabGroups = computed(() => {
  const rawGroups = [
    {
      name: t('settings.groups.core'),
      tabs: [
        { key: 'appearance', label: t('settings.p10.tabAppearance'), icon: Palette },
        { key: 'paths', label: t('settings.tabs.paths'), icon: Folder },
        { key: 'downloader', label: t('settings.tabs.downloader'), icon: Download },
        { key: 'relay', label: t('settings.tabs.relay'), icon: CloudDownload },
      ]
    },
    {
      name: t('settings.groups.sources'),
      tabs: [
        { key: 'sources', label: t('settings.tabs.sources'), icon: Globe },
        { key: 'mikan', label: t('settings.tabs.mikan'), icon: Antenna },
        { key: 'bangumi', label: t('settings.tabs.bangumi'), icon: Antenna },
      ]
    },
    {
      name: t('settings.groups.extensions'),
      tabs: [
        { key: 'plugins', label: t('settings.tabs.plugins'), icon: Sparkles },
        { key: 'ai', label: t('settings.tabs.ai'), icon: Cpu },
        { key: 'customRegex', label: t('settings.sections.customRegex'), icon: FileText },
        { key: 'notifications', label: t('settings.tabs.notifications'), icon: BellRing },
        { key: 'wash', label: t('settings.tabs.wash'), icon: SlidersHorizontal },
        { key: 'notify', label: t('settings.tabs.notify'), icon: Bell, pluginRequired: 'extended-notifiers' },
      ]
    },
    {
      name: t('settings.groups.system'),
      tabs: [
        { key: 'scheduler', label: t('settings.tabs.scheduler'), icon: Timer },
        { key: 'backup', label: t('settings.tabs.backup'), icon: Database },
        { key: 'logs', label: t('settings.tabs.logs'), icon: FileText },
        { key: 'account', label: t('settings.tabs.account'), icon: Lock },
      ]
    }
  ]

  return rawGroups.map(g => ({
    ...g,
    tabs: g.tabs.filter((tab: any) => !tab.pluginRequired || isPluginActive(tab.pluginRequired))
  }))
})

const allFlatTabs = computed(() => tabGroups.value.flatMap(g => g.tabs))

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
        { label: t('settings.fields.media'), key: 'TV_BASE_PATH', placeholder: './TV/Media/番剧' },
        { label: t('settings.fields.movieMedia'), key: 'MOVIE_BASE_PATH', placeholder: './TV/Media/剧场版' },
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
        { label: t('settings.fields.tmdbApiKey'), key: 'TMDB_API_KEY', placeholder: '32-char API Key / v3 Read Token', type: 'password' },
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
        { label: t('settings.fields.dingtalkWebhook'), key: 'DINGTALK_WEBHOOK', placeholder: 'https://oapi.dingtalk.com/...', testChannel: 'DingTalk' },
        { label: t('settings.fields.dingtalkSecret'), key: 'DINGTALK_SECRET', placeholder: 'SEC...', type: 'password' },
        { label: t('settings.fields.wecomWebhook'), key: 'WECOM_WEBHOOK', placeholder: 'https://qyapi.weixin.qq.com/...', testChannel: 'WeCom' },
        { label: t('settings.fields.feishuWebhook'), key: 'FEISHU_WEBHOOK', placeholder: 'https://open.feishu.cn/...', testChannel: 'Feishu' },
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
        { label: t('settings.fields.barkKey'), key: 'BARK_DEVICE_KEY', placeholder: 'Bark Device Key', testChannel: 'Bark' },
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

async function enableNotifyPlugin() {
  const p = pluginList.value.find(item => item.id === 'extended-notifiers')
  if (p && !p.enabled) await togglePlugin(p)
}

function getVal(key: string): string {
  return settings.value[key] || ''
}

function setVal(key: string, val: string) {
  settings.value[key] = val
}

function isConfigured(key: string): boolean {
  const val = settings.value[key]
  const field = allFields.value[key]
  if (field?.type === 'password') return val !== undefined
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

// MCP Server 状态与操作
const showMcpToken = ref(false)
const generatedMcpToken = ref('')
const mcpConfigured = computed(() => !!generatedMcpToken.value || settings.value.MCP_TOKEN_CONFIGURED === 'true')
const mcpGeneratingToken = ref(false)

const mcpEndpointUrl = computed(() => {
  const origin = typeof window !== 'undefined' && window.location?.origin ? window.location.origin : 'http://localhost:20001'
  return `${origin}/mcp/sse`
})

const mcpClaudeConfigJson = computed(() => {
  const token = generatedMcpToken.value || 'YOUR_MCP_TOKEN'
  const config = {
    mcpServers: {
      'ani-go': {
        url: mcpEndpointUrl.value,
        headers: {
          Authorization: `Bearer ${token}`
        }
      }
    }
  }
  return JSON.stringify(config, null, 2)
})

async function generateMCPToken() {
  mcpGeneratingToken.value = true
  try {
    const { data } = await request.post('/mcp/token/generate')
    if (data?.token) {
      generatedMcpToken.value = data.token
      showMcpToken.value = true
      saved.value = true
      setTimeout(() => { saved.value = false }, 2500)
      window.showToast?.(t('settings.mcp.tokenGenerated'), 'success')
    }
  } catch (e: any) {
    const errMsg = e.response?.data?.error || t('settings.mcp.generateFailed')
    if (window.showToast) window.showToast(errMsg, 'error')
    else error.value = errMsg
  } finally {
    mcpGeneratingToken.value = false
  }
}

function copyText(text: string) {
  if (!text) return
  navigator.clipboard.writeText(text)
  saved.value = true
  setTimeout(() => { saved.value = false }, 2000)
  window.showToast?.(t('settings.copied') || t('settings.p10.copiedClipboard'), 'success')
}

function copyClaudeConfig() {
  copyText(mcpClaudeConfigJson.value)
}

function copyCursorConfig() {
  copyText(mcpClaudeConfigJson.value)
}

// 自定义正则配置与测试
const customRegexList = ref<string[]>(Array(10).fill(''))
let savedRegex: string[] = Array(10).fill('')
let regexRead = 0
const customRegexCompiled = ref<string[]>([])
const customRegexLoading = ref(false)
const customRegexSaved = ref(false)
const regexTestTitle = ref('')
const regexTestResult = ref<any>(null)
const regexTesting = ref(false)

async function fetchCustomRegex() {
  if (savingSettings.value || customRegexLoading.value) return
  const sequence = ++regexRead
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
    }
    if (data.compiled && Array.isArray(data.compiled)) {
      customRegexCompiled.value = data.compiled
    }
  } catch (e: any) {
    console.error('获取自定义正则失败', e)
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

function rememberSavedRegex(changes: Record<string, string>) {
  for (let i = 0; i < savedRegex.length; i++) {
    const key = `custom_regex_${i}`
    if (key in changes) savedRegex[i] = changes[key]
  }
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
      await request.put('/settings', { settings: updates })
      rememberSavedRegex(updates)
    }
    const { data } = await request.post('/settings/custom-regex/reload')
    if (data.compiled && Array.isArray(data.compiled)) {
      customRegexCompiled.value = data.compiled
    }
    customRegexSaved.value = true
    setTimeout(() => { customRegexSaved.value = false }, 3000)
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.saveRegexFailed')
  } finally {
    customRegexLoading.value = false
  }
}

async function runRegexTest() {
  if (!regexTestTitle.value.trim()) return
  regexTesting.value = true
  regexTestResult.value = null
  try {
    const { data } = await request.post('/settings/custom-regex/test', {
      title: regexTestTitle.value.trim()
    })
    regexTestResult.value = data
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.testParseFailed')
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

async function fetchSettings() {
  if (savingSettings.value) return
  const sequence = ++settingsRead
  if (!settingsReady.value) loading.value = true
  try {
    const { data } = await request.get('/settings')
    if (sequence !== settingsRead) return
    const incoming = { ...data } as Record<string, string>
    incoming.AUTO_CHECK_UPDATE ??= localStorage.getItem('ani-go-auto-update') !== 'false' ? 'true' : 'false'
    const next = { ...incoming }
    for (const [key, value] of Object.entries(settings.value)) {
      if (value !== savedSettings[key]) next[key] = value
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
    if (Object.keys(changed).length) {
      await request.put('/settings', { settings: changed })
      Object.assign(savedSettings, changed)
      rememberSavedRegex(regexUpdates)
      if ('BGMTV_USER_TOKEN' in changed || 'BGMTV_MIRROR_DOMAINS' in changed || 'BGMTV_DOMAIN' in changed) {
        bgmGuardRefreshTick.value++
      }
    }
    saved.value = true
    window.showToast?.(t('settings.updateSuccess'), 'success')
    setTimeout(() => { saved.value = false }, 2500)
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.saveSettingsFailed')
    window.showToast?.(error.value, 'error')
  } finally {
    savingSettings.value = false
  }
  if (saved.value && Object.keys(regexUpdates).length) void fetchCustomRegex()
}

// 通知投递历史与健康度分析
const notifyLogs = ref<any[]>([])
const notifyLogsLoading = ref(false)
let notifyRead = 0
const notifyLogsTotal = ref(0)
const notifyLogsPage = ref(1)
const notifyLogsPageSize = ref(10)
const notifyFilterChannel = ref('all')
const notifyFilterStatus = ref('all')
const notifyStats = ref<{ total: number; success: number; failed: number; dlq: number; channel_stats: Record<string, { success: number; failed: number }> }>({
  total: 0, success: 0, failed: 0, dlq: 0, channel_stats: {}
})
const clearingLogs = ref(false)

async function fetchNotifyStats() {
  try {
    const { data } = await request.get('/notifications/stats')
    if (data) notifyStats.value = data
  } catch (e) {
    console.error('获取通知统计失败', e)
  }
}

async function fetchNotifyLogs() {
  const sequence = ++notifyRead
  notifyLogsLoading.value = true
  try {
    const { data } = await request.get('/notifications/logs', {
      params: {
        page: notifyLogsPage.value,
        pageSize: notifyLogsPageSize.value,
        channel: notifyFilterChannel.value === 'all' ? undefined : notifyFilterChannel.value,
        status: notifyFilterStatus.value === 'all' ? undefined : notifyFilterStatus.value,
      }
    })
    if (sequence !== notifyRead) return
    notifyLogs.value = data.logs || []
    notifyLogsTotal.value = data.total || 0
  } catch (e) {
    if (sequence === notifyRead) console.error('获取通知日志失败', e)
  } finally {
    if (sequence === notifyRead) notifyLogsLoading.value = false
  }
}

async function clearNotifyLogs() {
  if (!confirm(t('settings.p10.confirmClearNotify'))) return
  clearingLogs.value = true
  try {
    await request.delete('/notifications/logs')
    window.showToast?.(t('settings.p10.notifyHistoryCleared'), 'success')
    notifyLogsPage.value = 1
    await Promise.all([fetchNotifyLogs(), fetchNotifyStats()])
  } catch (e: any) {
    window.showToast?.(e.response?.data?.error || t('settings.p10.clearNotifyFailed'), 'error')
  } finally {
    clearingLogs.value = false
  }
}

async function sendTestNotify(channel: string) {
  try {
    const { data } = await request.post('/notify/test', {
      channel,
      title: t('settings.p10.testNotifyTitle'),
      message: t('settings.p10.testNotifyMessage', { channel })
    })
    if (data.success) {
      saved.value = true
      window.showToast?.(t('settings.p10.testNotifySent', { channel }), 'success')
      setTimeout(() => { saved.value = false }, 3000)
    } else {
      error.value = data.error || t('settings.p10.testSendFailed')
    }
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.testRequestFailed')
  }
}

async function fetchAIModels() {
  const protocol = getVal('AI_PROTOCOL')
  const endpoint = getVal('AI_ENDPOINT')
  const apiKey = getVal('AI_API_KEY')
  if (!endpoint) {
    error.value = t('settings.p10.enterApiEndpoint')
    return
  }
  modelLoading.value = true
  modelOptions.value = []
  try {
    const { data } = await request.post('/ai/models', { protocol, endpoint, apiKey }, { timeout: 15000 })
    if (data.success && data.models && data.models.length > 0) {
      modelOptions.value = data.models.map((m: string) => ({ label: m, value: m }))
      if (!getVal('AI_MODEL')) setVal('AI_MODEL', data.models[0])
      saved.value = true
      setTimeout(() => { saved.value = false }, 2000)
    } else {
      error.value = data.error || t('settings.p10.noModelsFound')
    }
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.fetchModelsFailed')
  } finally {
    modelLoading.value = false
  }
}

async function connectBangumi() {
  const newTab = window.open('', '_blank')
  try {
    const { data } = await request.get('/bangumi/auth/link')
    if (data.url) {
      if (newTab) newTab.location.href = data.url
      else window.open(data.url, '_blank')
    } else {
      newTab?.close()
      error.value = t('settings.p10.authLinkEmpty')
    }
  } catch (e: any) {
    newTab?.close()
    error.value = e.response?.data?.error || t('settings.p10.fetchAuthLinkFailed')
  }
}

async function testMirrors() {
  mirrorTesting.value = true
  mirrorResults.value = []
  try {
    const endpoint = activeTab.value === 'bangumi' ? '/bgm/test-mirrors' : '/mikan/test-mirrors'
    const { data } = await request.post(endpoint, {}, { timeout: 15000 })
    mirrorResults.value = data || []
  } catch {
    error.value = t('settings.p10.speedTestFailed')
  } finally {
    mirrorTesting.value = false
  }
}

async function selectMirror(domain: string) {
  try {
    const isBgm = activeTab.value === 'bangumi'
    const endpoint = isBgm ? '/bgm/select-mirror' : '/mikan/select-mirror'
    const key = isBgm ? 'BGMTV_DOMAIN' : 'MIKAN_DOMAIN'
    await request.post(endpoint, { domain })
    setVal(key, domain)
    selectedMirror.value = domain
    window.showToast?.(t('settings.p10.switchedMirror', { domain }), 'success')
  } catch {
    error.value = t('settings.p10.switchMirrorFailed')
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

// 插件管理逻辑
async function fetchPlugins(afterChange = false) {
  const currentRequest = ++pluginListRequest
  pluginLoading.value = true
  try {
    const { data } = await request.get('/plugins')
    if (currentRequest !== pluginListRequest) return false
    if (!Array.isArray(data)) throw new Error()
    pluginList.value = data
    pluginListError.value = ''
    if (activeTab.value === 'notify' && pluginList.value.some(p => p.id === 'extended-notifiers' && p.enabled && !pluginRunning(p))) {
      activeTab.value = 'plugins'
    }
    return true
  } catch {
    if (currentRequest === pluginListRequest) {
      pluginListError.value = afterChange ? 'settings.plugins.refreshFailed' : 'settings.plugins.listFailed'
    }
    return false
  } finally {
    if (currentRequest === pluginListRequest) pluginLoading.value = false
  }
}

async function reloadPlugins() {
  pluginLoading.value = true
  try {
    await request.post('/plugins/reload')
    if (!await fetchPlugins(true)) return
    saved.value = true
    window.showToast?.(t('settings.p10.pluginsReloaded'), 'success')
    setTimeout(() => { saved.value = false }, 2500)
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.plugins.reloadFailed')
  } finally {
    pluginLoading.value = false
  }
}

async function togglePlugin(p: { id: string; enabled: boolean; status?: string; error?: string }) {
  if (pendingPlugins.value.has(p.id)) return
  pendingPlugins.value.add(p.id)
  try {
    const { data } = await request.post('/plugins/toggle', { id: p.id, enabled: !p.enabled })
    p.enabled = data.enabled
    p.status = data.status
    p.error = data.error
    if (!await fetchPlugins(true)) return
    saved.value = true
    setTimeout(() => { saved.value = false }, 2000)
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.plugins.toggleFailed')
  } finally {
    pendingPlugins.value.delete(p.id)
  }
}

async function deletePlugin(id: string) {
  if (pendingPlugins.value.has(id) || !confirm(t('settings.plugins.deleteConfirm'))) return
  pendingPlugins.value.add(id)
  try {
    await request.delete(`/plugins/${encodeURIComponent(id)}`)
    if (!await fetchPlugins(true)) return
    saved.value = true
    setTimeout(() => { saved.value = false }, 2000)
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.plugins.deleteFailed')
  } finally {
    pendingPlugins.value.delete(id)
  }
}

function openAddPluginModal() {
  if (pluginSaving.value) return
  ++pluginFileRequest
  pluginFileReading.value = false
  pluginForm.value = {
    id: '',
    name: '',
    description: '',
    version: '1.0.0',
    author: 'User',
    author_url: '',
    type: 'webhook',
    url: '',
    secret: '',
    events: ['download.completed', 'file.organized']
  }
  pluginJsonText.value = JSON.stringify({
    name: t('settings.plugins.exampleName'),
    description: t('settings.plugins.exampleDescription'),
    version: '1.0.0',
    type: 'webhook',
    url: 'https://your-server.com/webhook',
    events: ['download.completed', 'file.organized']
  }, null, 2)
  pluginJsonError.value = ''
  showPluginModal.value = true
}

function newCustomPluginID() {
  const bytes = crypto.getRandomValues(new Uint8Array(16))
  return 'custom-' + Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
}

async function submitPluginForm() {
  if (pluginSaving.value || pluginFileReading.value) return
  pluginSaving.value = true
  pluginJsonError.value = ''
  try {
    if (pluginModalTab.value === 'webhook') {
      if (!pluginForm.value.name.trim()) throw new Error(t('settings.plugins.nameRequired'))
      if (!pluginForm.value.url.trim()) throw new Error(t('settings.plugins.urlRequired'))
      if (pluginForm.value.events.length === 0) throw new Error(t('settings.plugins.eventsRequired'))
      pluginForm.value.id ||= newCustomPluginID()
      await request.post('/plugins/save', pluginForm.value)
    } else {
      const parsed = JSON.parse(pluginJsonText.value)
      const isBundle = Array.isArray(parsed)
      const items = isBundle ? parsed : [parsed]
      if (!items.length || items.some(item => !item || typeof item !== 'object' || Array.isArray(item))) {
        throw new Error(t('settings.plugins.invalidManifest'))
      }
      for (const item of items) {
        if (item.id == null || (typeof item.id === 'string' && !item.id.trim())) item.id = newCustomPluginID()
      }
      for (const [index, item] of items.entries()) {
        try {
          await request.post('/plugins/save', item)
        } catch (e: any) {
          pluginJsonText.value = JSON.stringify(isBundle ? items.slice(index) : item, null, 2)
          if (!index) throw e
          const reason = e.response?.data?.error || e.message || t('settings.plugins.saveFailed')
          pluginJsonError.value = t('settings.plugins.partialImport', { count: index, total: items.length, reason })
          await fetchPlugins(true)
          return
        }
      }
    }
    showPluginModal.value = false
    if (!await fetchPlugins(true)) return
    saved.value = true
    setTimeout(() => { saved.value = false }, 2500)
  } catch (e: any) {
    pluginJsonError.value = e.response?.data?.error || e.message || t('settings.plugins.saveFailed')
  } finally {
    pluginSaving.value = false
  }
}

function exportPluginsJSON() {
  if (!customPlugins.value.length || pluginListError.value) return
  const dataStr = 'data:application/json;charset=utf-8,' + encodeURIComponent(JSON.stringify(customPlugins.value, null, 2))
  const dlAnchor = document.createElement('a')
  dlAnchor.setAttribute('href', dataStr)
  dlAnchor.setAttribute('download', `anigo-plugins-${new Date().toISOString().slice(0, 10)}.json`)
  dlAnchor.click()
}

async function handlePluginFileImport(e: Event) {
  const input = e.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file || pluginSaving.value) return
  input.value = ''
  const current = ++pluginFileRequest
  pluginFileReading.value = true
  pluginJsonError.value = ''
  try {
    const contents = await file.text()
    if (current === pluginFileRequest) pluginJsonText.value = contents
  } catch {
    if (current === pluginFileRequest) pluginJsonError.value = t('settings.plugins.fileReadFailed')
  } finally {
    if (current === pluginFileRequest) pluginFileReading.value = false
  }
}

// 数据迁移状态与操作
const showMigrateModal = ref(false)
const migrateMode = ref<'upload' | 'path'>('upload')
const migrateFile = ref<File | null>(null)
const migratePath = ref('data/autobangumi.db')
const migrating = ref(false)
const migrateResult = ref<any>(null)
const migrateError = ref('')

function openMigrateModal() {
  migrateFile.value = null
  migratePath.value = 'data/autobangumi.db'
  migrateResult.value = null
  migrateError.value = ''
  showMigrateModal.value = true
}

function onMigrateFileSelect(e: any) {
  const file = e.target.files?.[0]
  if (file) {
    migrateFile.value = file
    migrateError.value = ''
  }
}

async function executeMigration() {
  migrating.value = true
  migrateError.value = ''
  migrateResult.value = null
  try {
    if (migrateMode.value === 'upload') {
      if (!migrateFile.value) {
        throw new Error(t('settings.p10.selectMigrateFile'))
      }
      const formData = new FormData()
      formData.append('file', migrateFile.value)
      const { data } = await request.post('/migrate', formData, {
        headers: { 'Content-Type': 'multipart/form-data' }
      })
      migrateResult.value = data.stats || data
      window.showToast?.(t('settings.migrate.resultTitle'), 'success')
      await fetchPlugins()
    } else {
      if (!migratePath.value.trim()) {
        throw new Error(t('settings.p10.enterSourceDbPath'))
      }
      const { data } = await request.post('/migrate', { source_path: migratePath.value.trim() })
      migrateResult.value = data.stats || data
      window.showToast?.(t('settings.migrate.resultTitle'), 'success')
      await fetchPlugins()
    }
  } catch (e: any) {
    migrateError.value = e.response?.data?.error || e.message || t('settings.p10.migrateFailed')
    window.showToast?.(migrateError.value, 'error')
  } finally {
    migrating.value = false
  }
}

// 备份管理操作
async function fetchBackupList() {
  backupLoading.value = true
  try {
    const { data } = await request.get('/backup/list')
    backupList.value = data || []
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.fetchBackupsFailed')
  } finally {
    backupLoading.value = false
  }
}

async function createBackup() {
  creatingBackup.value = true
  try {
    await request.post('/backup/create', { include_episodes: showBackupEpisodes.value })
    saved.value = true
    window.showToast?.(t('settings.p10.backupCreated'), 'success')
    setTimeout(() => { saved.value = false }, 2500)
    await fetchBackupList()
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.createBackupFailed')
  } finally {
    creatingBackup.value = false
  }
}

async function restoreBackup(name: string) {
  if (!confirm(t('settings.p10.confirmRestoreBackup', { name }))) return
  restoringBackup.value = true
  try {
    await request.post('/backup/restore', { name })
    alert(t('settings.p10.restoreSuccessAlert'))
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.restoreBackupFailed')
  } finally {
    restoringBackup.value = false
  }
}

async function deleteBackup(name: string) {
  if (!confirm(t('settings.p10.confirmDeleteBackup', { name }))) return
  deletingBackup.value = name
  try {
    await request.delete(`/backup/${name}`)
    await fetchBackupList()
  } catch (e: any) {
    error.value = e.response?.data?.error || t('settings.p10.deleteBackupFailed')
  } finally {
    deletingBackup.value = null
  }
}

async function downloadBackup(name: string) {
  try {
    const response = await fetch(`/api/backup/download/${name}`, {
      headers: { 'Authorization': `Bearer ${localStorage.getItem('token')}` }
    })
    if (!response.ok) throw new Error(t('settings.p10.downloadFailed'))
    const blob = await response.blob()
    const url = window.URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = name
    a.click()
    window.URL.revokeObjectURL(url)
  } catch (e: any) {
    error.value = e.message || t('settings.p10.downloadBackupFailed')
  }
}

function formatBackupSize(bytes: number): string {
  if (bytes > 1e6) return (bytes / 1e6).toFixed(1) + ' MB'
  if (bytes > 1e3) return (bytes / 1e3).toFixed(0) + ' KB'
  return bytes + ' B'
}

function formatBackupTime(timeStr: string): string {
  return new Date(timeStr).toLocaleString('zh-CN', {
    year: 'numeric', month: 'short', day: 'numeric',
    hour: '2-digit', minute: '2-digit'
  })
}

async function fetchLogs() {
  if (logLoading.value) return
  logLoading.value = true
  try {
    const { data } = await request.get('/logs?lines=300')
    if (data && Array.isArray(data.lines)) logs.value = data.lines
    else if (Array.isArray(data)) logs.value = data
    else logs.value = []
    if (autoScrollBottom.value) {
      setTimeout(() => {
        if (logContainerRef.value) logContainerRef.value.scrollTop = logContainerRef.value.scrollHeight
      }, 50)
    }
  } catch (e) {
    console.error('获取系统日志失败:', e)
  } finally {
    logLoading.value = false
  }
}

function copyAllLogs() {
  const content = (Array.isArray(logs.value) ? logs.value : []).join('\n')
  navigator.clipboard.writeText(content)
  window.showToast?.(t('settings.p10.allLogsCopied'), 'success')
}

function pollLogsIfVisible() {
  if (activeTab.value === 'logs' && autoRefreshLogs.value && (typeof document === 'undefined' || !document.hidden)) {
    void fetchLogs()
  }
}

watch(() => activeTab.value === 'logs' && autoRefreshLogs.value, (val) => {
  if (val) {
    if (!logTimer) logTimer = setInterval(pollLogsIfVisible, 3000)
  } else if (logTimer) {
    clearInterval(logTimer)
    logTimer = null
  }
})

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
    localStorage.removeItem('token')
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

function handleGlobalKeydown(e: KeyboardEvent) {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
    e.preventDefault()
    saveAll()
  }
}

function loadTabResources(tab: string) {
  if (tab === 'logs') fetchLogs()
  else if (tab === 'customRegex') fetchCustomRegex()
  else if (tab === 'backup') fetchBackupList()
  else if (tab === 'notify') {
    fetchNotifyLogs()
    fetchNotifyStats()
  }
}

watch(activeTab, (newTab) => {
  loadTabResources(newTab)
})

onMounted(() => {
  fetchSettings()
  fetchPlugins()
  loadTabResources(activeTab.value)
  window.addEventListener('keydown', handleGlobalKeydown)
  if (typeof document !== 'undefined') document.addEventListener('visibilitychange', pollLogsIfVisible)
})

onUnmounted(() => {
  window.removeEventListener('keydown', handleGlobalKeydown)
  if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', pollLogsIfVisible)
  if (logTimer) clearInterval(logTimer)
})

const settingsCtx = reactive({
  canSelfUpdate,
  triggerUpdate,
  updating,
  hasNewVersion,
  latestVersion,
  currentVersion,
  triggerManualCheckUpdate,
  handleAvatarFileChange,
  handlePluginFileImport,
  availablePluginEvents,
  toggleAutoCheckUpdate,
  changedRegexSettings,
  testingDownloaderKey,
  customRegexCompiled,
  handleGlobalKeydown,
  onMigrateFileSelect,
  mcpClaudeConfigJson,
  triggerAvatarSelect,
  notifyFilterChannel,
  pluginIconComponent,
  bgmGuardRefreshTick,
  rememberSavedRegex,
  enableNotifyPlugin,
  customRegexLoading,
  notifyFilterStatus,
  openAddPluginModal,
  manualCheckMsgType,
  currentTabSections,
  mcpGeneratingToken,
  pluginSourceFilter,
  showBackupEpisodes,
  notifyLogsPageSize,
  notifyLogsLoading,
  rssInspectLoading,
  pollLogsIfVisible,
  exportPluginsJSON,
  generatedMcpToken,
  manualCheckResult,
  newCustomPluginID,
  pluginFileReading,
  pluginListRequest,
  pluginFileRequest,
  submitPluginForm,
  copyCursorConfig,
  fetchCustomRegex,
  executeMigration,
  customRegexSaved,
  isValidAvatarUrl,
  showMigrateModal,
  fetchNotifyStats,
  copyClaudeConfig,
  loadTabResources,
  generateMCPToken,
  openMigrateModal,
  formatBackupTime,
  formatBackupSize,
  rssInspectResult,
  changingPassword,
  autoScrollBottom,
  isSwitchEnabled,
  pluginJsonError,
  fetchBackupList,
  showPluginModal,
  avatarUploading,
  confirmPassword,
  saveCustomRegex,
  fetchNotifyLogs,
  restoringBackup,
  clearNotifyLogs,
  pluginListError,
  notifyLogsTotal,
  currentLogLevel,
  regexTestResult,
  customRegexList,
  rssInspectError,
  avatarFileInput,
  autoRefreshLogs,
  logContainerRef,
  isPluginActive,
  regexTestTitle,
  sendTestNotify,
  downloadBackup,
  testDownloader,
  connectBangumi,
  pluginModalTab,
  pendingPlugins,
  changePassword,
  mcpEndpointUrl,
  checkingUpdate,
  savingSettings,
  pluginJsonText,
  selectedMirror,
  deletingBackup,
  visiblePlugins,
  creatingBackup,
  notifyLogsPage,
  manualCheckMsg,
  togglePassword,
  migrateResult,
  showPasswords,
  restoreBackup,
  mirrorResults,
  mirrorTesting,
  passwordError,
  settingsReady,
  sectionsByTab,
  reloadPlugins,
  mcpConfigured,
  saveAvatarUrl,
  rssInspectUrl,
  avatarSuccess,
  fetchAIModels,
  customPlugins,
  pluginRunning,
  pluginLoading,
  fetchSettings,
  runRSSInspect,
  savedSettings,
  backupLoading,
  runRegexTest,
  toggleSwitch,
  deletePlugin,
  regexTesting,
  createBackup,
  fetchPlugins,
  pluginSaving,
  deleteBackup,
  settingsRead,
  filteredLogs,
  fillMikanRSS,
  showMcpToken,
  selectMirror,
  migrateError,
  clearingLogs,
  isConfigured,
  togglePlugin,
  modelLoading,
  modelOptions,
  allFlatTabs,
  migratePath,
  newPassword,
  testMirrors,
  passwordMsg,
  avatarError,
  copyAllLogs,
  migrateFile,
  migrateMode,
  selectValue,
  notifyStats,
  oldPassword,
  clearAvatar,
  logLoading,
  pluginForm,
  savedRegex,
  notifyLogs,
  notifyRead,
  backupList,
  pluginList,
  fetchLogs,
  logFilter,
  regexRead,
  activeTab,
  logLevels,
  inputType,
  migrating,
  allFields,
  tabGroups,
  settings,
  logTimer,
  copyText,
  loading,
  saveAll,
  getVal,
  setVal,
  error,
  saved,
  logs
})
</script>

<template>
  <div class="space-y-5 pb-16">
    <!-- 顶部 Preferences 操作栏 -->
    <section class="v2-panel p-4 sm:p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
      <div class="flex items-center gap-3 min-w-0">
        <div>
          <div class="flex items-center gap-2.5 flex-wrap">
            <h1 class="text-lg sm:text-xl font-bold tracking-tight text-[var(--v2-ink)]">{{ $t('settings.title') }}</h1>
            <span v-if="currentVersion" class="v2-pill font-mono text-[11px]">{{ currentVersion }}</span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ $t('settings.subtitle') }}</p>
        </div>
      </div>

      <button
        type="button"
        @click="saveAll"
        class="v2-btn v2-btn-primary shrink-0"
        :disabled="loading || !settingsReady || savingSettings || customRegexLoading"
      >
        <Check :size="15" />
        <span>{{ $t('settings.saveAll') }}</span>
        <kbd class="hidden md:inline-block font-mono text-[10px] px-1.5 py-0.5 rounded bg-black/20">{{ $t('settings.ctrlS') }}</kbd>
      </button>
    </section>

    <div v-if="saved" class="v2-panel border-emerald-500/35 bg-emerald-500/10 text-emerald-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
      <span>{{ $t('settings.updateSuccess') }} — {{ $t('settings.updateSuccessDesc') }}</span>
      <button type="button" @click="saved = false"><X :size="14" /></button>
    </div>

    <div v-if="error" class="v2-panel border-red-500/35 bg-red-500/10 text-red-400 px-4 py-3 flex items-center justify-between text-xs font-medium">
      <span>{{ error }}</span>
      <button type="button" @click="error = ''"><X :size="14" /></button>
    </div>

    <div v-if="loading" class="flex justify-center py-24">
      <span class="loading loading-spinner loading-lg text-[var(--v2-accent)]"></span>
    </div>

    <!-- Linear 风格双栏 Preferences -->
    <div v-else class="flex flex-col lg:flex-row gap-6 items-start">
      <!-- 移动端横向标签条（带左右渐变遮罩提示可横滑） -->
      <div class="lg:hidden w-full relative sticky top-14 z-20">
        <div class="pointer-events-none absolute inset-y-0 left-0 w-5 rounded-l-xl bg-gradient-to-r from-[var(--v2-surface)] to-transparent z-10"></div>
        <div class="pointer-events-none absolute inset-y-0 right-0 w-5 rounded-r-xl bg-gradient-to-l from-[var(--v2-surface)] to-transparent z-10"></div>
        <div class="w-full overflow-x-auto no-scrollbar flex items-center gap-1.5 v2-panel p-1.5 px-3">
          <button
            v-for="tab in allFlatTabs"
            :key="tab.key"
            type="button"
            @click="activeTab = tab.key"
            class="px-3 py-1.5 rounded-lg text-xs font-semibold whitespace-nowrap flex items-center gap-1.5 shrink-0 transition-colors cursor-pointer"
            :class="activeTab === tab.key ? 'bg-[var(--v2-accent)] text-white' : 'text-[var(--v2-ink-muted)]'"
          >
            <component :is="tab.icon" :size="13" />
            <span>{{ tab.label }}</span>
          </button>
        </div>
      </div>

      <!-- 桌面端左侧粘性分类栏 -->
      <aside class="hidden lg:block w-60 shrink-0 lg:sticky lg:top-20 v2-panel p-3 space-y-4">
        <div v-for="group in tabGroups" :key="group.name" class="space-y-1">
          <div class="px-2.5 py-1 text-[11px] font-semibold uppercase tracking-wider text-[var(--v2-ink-subtle)]">
            {{ group.name }}
          </div>
          <button
            v-for="tab in group.tabs"
            :key="tab.key"
            type="button"
            @click="activeTab = tab.key"
            class="w-full flex items-center justify-between px-2.5 py-2 rounded-lg text-[13px] transition-colors cursor-pointer"
            :class="activeTab === tab.key
              ? 'bg-[var(--v2-accent)]/12 text-[var(--v2-accent)] font-semibold'
              : 'text-[var(--v2-ink-muted)] hover:text-[var(--v2-ink)] hover:bg-[var(--v2-surface-2)] font-medium'"
          >
            <div class="flex items-center gap-2 min-w-0">
              <component :is="tab.icon" :size="15" class="shrink-0" />
              <span class="truncate">{{ tab.label }}</span>
            </div>
            <span v-if="activeTab === tab.key" class="w-1.5 h-1.5 rounded-full bg-[var(--v2-accent)] shrink-0"></span>
          </button>
        </div>
      </aside>

      <!-- 右侧内容区 -->
      <div class="flex-1 min-w-0 w-full space-y-5">
        <!-- 外观与多套主题工坊 -->
        <ThemeAppearancePanel v-if="activeTab === 'appearance'" />

        <!-- 统一事件推送与多渠道热切换配置面板 -->
        <NotificationCenterPanel v-if="activeTab === 'notifications'" />

        <!-- 远程中转下载热配置面板 -->
        <RemoteRelayPanel v-if="activeTab === 'relay'" />

        <SettingsMirrorsTab :ctx="settingsCtx" />
        <!-- Bangumi 同步与清旧种（热切换卡片） -->
        <MediaSyncCleanupPanel v-if="activeTab === 'bangumi'" :bgm-refresh-tick="bgmGuardRefreshTick" />

        <!-- AI 预算警示横幅 -->
        <div v-if="activeTab === 'ai'" class="v2-panel border-amber-500/35 bg-amber-500/8 p-5 space-y-2.5">
          <div class="flex items-center gap-2 font-bold text-sm text-amber-400">
            <AlertCircle :size="17" />
            <span>{{ $t('settings.ai.warningTitle') }}</span>
          </div>
          <p class="text-xs text-[var(--v2-ink-muted)] leading-relaxed">{{ $t('settings.ai.warningDesc') }}</p>
          <div class="flex flex-wrap items-center gap-2 pt-1">
            <span class="v2-pill !h-auto !whitespace-normal max-w-full py-1 leading-snug font-mono text-[11px] border-amber-500/30 text-amber-400">{{ $t('settings.ai.badgeRecommend') }}: DeepSeek-V3 / Gemini 2.0 Flash / Ollama</span>
            <span class="v2-pill !h-auto !whitespace-normal max-w-full py-1 leading-snug font-mono text-[11px] border-amber-500/30 text-amber-400">{{ $t('settings.ai.badgeProtection') }}</span>
          </div>
        </div>

        <!-- 通用配置分组渲染（paths, downloader, sources, mikan, bangumi, ai, notify, scheduler, backup） -->
        <template v-if="currentTabSections.length > 0">
          <div v-for="section in currentTabSections" :key="section.title" class="v2-panel p-5 sm:p-6 space-y-5">
            <div class="border-b border-[var(--v2-border)] pb-3">
              <h3 class="text-sm font-bold text-[var(--v2-ink)]">{{ section.title }}</h3>
              <p class="text-xs text-[var(--v2-ink-muted)] mt-0.5">{{ section.desc }}</p>
            </div>

            <div class="grid gap-4">
              <div v-for="field in section.fields" :key="field.key" class="space-y-1.5">
                <!-- 布尔 Switch 行 -->
                <div v-if="field.type === 'switch'" class="v2-panel-muted p-3.5 flex items-center justify-between gap-4">
                  <div class="min-w-0">
                    <div class="text-xs font-semibold text-[var(--v2-ink)]">{{ field.label }}</div>
                    <p v-if="field.hint" class="text-[11px] text-[var(--v2-ink-muted)] mt-0.5">{{ field.hint }}</p>
                    <p class="text-[10px] font-mono text-[var(--v2-ink-subtle)] mt-0.5">
                      {{ field.key }} = {{ isSwitchEnabled(field.key) ? 'true' : 'false' }}
                    </p>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    class="v2-switch"
                    :aria-checked="isSwitchEnabled(field.key)"
                    :aria-label="field.label"
                    @click="toggleSwitch(field.key)"
                  >
                    <span class="v2-switch-thumb"></span>
                  </button>
                </div>

                <!-- 常规控件 -->
                <template v-else>
                  <div class="flex items-center justify-between gap-2">
                    <label class="text-xs font-semibold text-[var(--v2-ink-muted)] flex items-center gap-1.5">
                      <span>{{ field.label }}</span>
                      <span v-if="isConfigured(field.key)" class="w-1.5 h-1.5 rounded-full bg-emerald-400"></span>
                    </label>
                    <button
                      v-if="field.testChannel"
                      type="button"
                      class="text-xs font-semibold text-[var(--v2-accent)] hover:underline cursor-pointer bg-transparent border-0 p-0"
                      @click="sendTestNotify(field.testChannel)"
                    >
                      {{ $t('settings.notify.sendTest') }}
                    </button>
                    <button
                      v-if="field.testDownloader"
                      type="button"
                      class="text-xs font-semibold text-[var(--v2-accent)] hover:underline flex items-center gap-1 cursor-pointer bg-transparent border-0 p-0"
                      :disabled="testingDownloaderKey === field.testDownloader"
                      @click="testDownloader(field.testDownloader)"
                    >
                      <Play :size="11" />
                      <span>{{ testingDownloaderKey === field.testDownloader ? $t('settings.testing') : $t('settings.testNow') }}</span>
                    </button>
                  </div>

                  <select
                    v-if="field.type === 'select'"
                    :value="selectValue(field)"
                    @change="(e: Event) => setVal(field.key, (e.target as HTMLSelectElement).value)"
                    class="v2-input cursor-pointer"
                  >
                    <option v-for="opt in field.selectOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                  </select>

                  <!-- AI 模型专用输入 + 拉取组合 -->
                  <div v-else-if="field.key === 'AI_MODEL'" class="space-y-2">
                    <div class="flex gap-2">
                      <input
                        type="text"
                        :value="getVal(field.key)"
                        @input="(e: Event) => setVal(field.key, (e.target as HTMLInputElement).value)"
                        :placeholder="field.placeholder"
                        class="v2-input font-mono text-xs flex-1"
                      />
                      <button
                        type="button"
                        @click="fetchAIModels"
                        :disabled="modelLoading || !getVal('AI_ENDPOINT')"
                        class="v2-btn shrink-0"
                        :title="$t('settings.ai.fetchTooltip')"
                      >
                        <RefreshCw :size="13" :class="{ 'animate-spin': modelLoading }" />
                        <span>{{ modelLoading ? $t('settings.ai.loadingModels') : $t('settings.ai.fetchModels') }}</span>
                      </button>
                    </div>
                    <select
                      v-if="modelOptions.length"
                      :value="getVal('AI_MODEL')"
                      @change="(e: Event) => setVal('AI_MODEL', (e.target as HTMLSelectElement).value)"
                      class="v2-input font-mono text-xs cursor-pointer"
                    >
                      <option v-for="opt in modelOptions" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
                    </select>
                  </div>

                  <div v-else class="relative">
                    <input
                      :type="inputType(field)"
                      :value="getVal(field.key)"
                      @input="(e: Event) => setVal(field.key, (e.target as HTMLInputElement).value)"
                      :placeholder="field.placeholder"
                      autocomplete="off"
                      class="v2-input font-mono text-xs pr-9"
                    />
                    <button
                      v-if="field.type === 'password'"
                      type="button"
                      @click="togglePassword(field.key)"
                      class="absolute right-2.5 top-1/2 -translate-y-1/2 text-[var(--v2-ink-subtle)] hover:text-[var(--v2-ink)]"
                    >
                      <EyeOff v-if="showPasswords.has(field.key)" :size="14" />
                      <Eye v-else :size="14" />
                    </button>
                  </div>
                </template>
              </div>
            </div>
          </div>
        </template>

        <SettingsAiTab :ctx="settingsCtx" />
        <!-- 自动洗版热切换配置 -->
        <AutoWashPanel v-if="activeTab === 'wash'" />

        <SettingsCustomRegexTab :ctx="settingsCtx" />
        <SettingsNotifyTab :ctx="settingsCtx" />
        <SettingsPluginsTab :ctx="settingsCtx" />
        <SettingsBackupTab :ctx="settingsCtx" />
        <!-- 实时运行日志控制台 -->
        <CacheStatsCard v-if="activeTab === 'logs'" />
        <SettingsLogsTab :ctx="settingsCtx" />
        <SettingsAccountTab :ctx="settingsCtx" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.no-scrollbar {
  -ms-overflow-style: none;
  scrollbar-width: none;
}
.no-scrollbar::-webkit-scrollbar {
  display: none;
}
</style>

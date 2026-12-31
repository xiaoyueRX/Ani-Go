import type { RouteMeta, RouteRecordRaw } from 'vue-router'

declare module 'vue-router' {
  interface RouteMeta {
    sourceModule?: string
    isSubPage?: boolean
    hideBottomNav?: boolean
  }
}

const pages = {
  Login: () => import('../views/Login.vue'),
  Layout: () => import('../views/Layout.vue'),
  Schedule: () => import('../views/Schedule.vue'),
  Subscriptions: () => import('../views/Subscriptions.vue'),
  Search: () => import('../views/Search.vue'),
  SubscriptionForm: () => import('../views/SubscriptionForm.vue'),
  SubscriptionDetail: () => import('../views/SubscriptionDetail.vue'),
  Downloads: () => import('../views/Downloads.vue'),
  SettingsPage: () => import('../views/SettingsPage.vue'),
}

function view(name: keyof typeof pages, extraMeta: RouteMeta = {}) {
  return { component: pages[name], meta: { sourceModule: `src/views/${name}.vue`, ...extraMeta } }
}

const primaryMeta: RouteMeta = { isSubPage: false, hideBottomNav: false }
const subPageMeta: RouteMeta = { isSubPage: true, hideBottomNav: true }

export const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'login',
    ...view('Login'),
  },
  {
    path: '/',
    ...view('Layout'),
    children: [
      {
        path: '',
        redirect: '/schedule',
      },
      // 一级主导航页面（显示移动端底栏）
      {
        path: 'schedule',
        name: 'schedule',
        ...view('Schedule', primaryMeta),
      },
      {
        path: 'subscriptions',
        name: 'subscriptions',
        ...view('Subscriptions', primaryMeta),
      },
      {
        path: 'search',
        name: 'search',
        ...view('Search', primaryMeta),
      },
      // 二级子页面（隐藏移动端底栏）
      {
        path: 'subscriptions/new',
        name: 'subscription-create',
        ...view('SubscriptionForm', subPageMeta),
      },
      {
        path: 'subscriptions/:id',
        name: 'subscription-detail',
        ...view('SubscriptionDetail', subPageMeta),
      },
      {
        path: 'downloads',
        name: 'downloads',
        ...view('Downloads', primaryMeta),
      },
      {
        path: 'settings',
        name: 'settings',
        ...view('SettingsPage', primaryMeta),
      },
    ],
  },
]

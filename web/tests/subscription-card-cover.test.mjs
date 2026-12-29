import assert from 'node:assert/strict'
import { createRequire } from 'node:module'
import test from 'node:test'
import * as vue from 'vue'
const { nextTick, reactive } = vue
import { view } from './view.mjs'

const { Image } = createRequire(import.meta.url)('lucide-vue-next')
const first = '/api/proxy/image?url=first'
const second = '/api/proxy/image?url=second'

function imageEvent(src, isConnected = true) {
  const target = { src, isConnected }
  return { target, currentTarget: target }
}

function renderPoster(posterNode) {
  const raw = posterNode?.props || {}
  const props = {
    titleCn: raw.titleCn ?? raw['title-cn'],
    season: raw.season,
    currentEpisodes: raw.currentEpisodes ?? raw['current-episodes'],
    totalEpisodes: raw.totalEpisodes ?? raw['total-episodes'],
    coverSrc: raw.coverSrc ?? raw['cover-src'],
    isImageLoaded: raw.isImageLoaded ?? raw['is-image-loaded'],
    progress: raw.progress,
    progressBarColor: raw.progressBarColor ?? raw['progress-bar-color'],
    batchDeleteMode: raw.batchDeleteMode ?? raw['batch-delete-mode'],
    batchSelected: raw.batchSelected ?? raw['batch-selected'],
  }
  const { component: render } = view('components/subscription/SubscriptionCardPoster', {}, { props, inlineTemplate: true })
  const root = render({ $t: key => key }, [])
  const attach = node => {
    if (!node) return
    if (node.type === 'img' && node.props) {
      node.props.onLoad = raw.onCoverLoad
      node.props.onError = raw.onCoverError
    }
    if (Array.isArray(node.children)) node.children.forEach(attach)
  }
  attach(root)
  return root
}

function find(node, matches) {
  if (!node) return
  if (matches(node)) return node
  if (node.props && 'cover-src' in node.props && 'is-image-loaded' in node.props) {
    const found = find(renderPoster(node), matches)
    if (found) return found
  }
  if (Array.isArray(node.children)) {
    for (const child of node.children) {
      const found = find(child, matches)
      if (found) return found
    }
  }
}

function card(url) {
  const sub = reactive({ title_cn: '合成订阅', cover_url: url, enabled: true })
  const { component: render } = view('components/SubscriptionCard', {}, { props: { sub }, inlineTemplate: true })
  const cache = []
  return {
    async changeCover(url) {
      sub.cover_url = url
      await nextTick()
    },
    cover() {
      const root = render({ $t: key => key }, cache)
      return {
        skeleton: Boolean(find(root, node => node.props?.class?.split(' ').includes('skeleton'))),
        icon: Boolean(find(root, node => node.type === Image)),
        image: find(root, node => node.type === 'img')?.props,
      }
    },
  }
}

test('没有封面的卡片仅显示图标，添加或移除封面时随之切换', async () => {
  const c = card('')
  const emptyCover = { skeleton: false, icon: true, image: undefined }
  assert.deepEqual(c.cover(), emptyCover)
  await c.changeCover(first)
  assert.equal(c.cover().skeleton, true)
  assert.equal(c.cover().icon, false)
  assert.equal(c.cover().image.src, first)
  c.cover().image.onLoad(imageEvent(first))
  assert.equal(c.cover().skeleton, false)
  await c.changeCover('')
  assert.deepEqual(c.cover(), emptyCover)
})

for (const failed of [false, true]) {
  test(`替换${failed ? '已显示错误占位图' : '已加载'}的封面时等新图片加载`, async () => {
    const c = card(first)
    const initial = c.cover()
    assert.equal(initial.skeleton, true)
    if (failed) {
      const event = imageEvent(first)
      initial.image.onError(event)
      assert.match(event.target.src, /^data:image\/svg\+xml,/)
      assert.equal(c.cover().skeleton, true)
    }
    initial.image.onLoad(imageEvent(first))
    assert.equal(c.cover().skeleton, false)
    await c.changeCover(second)
    const replacement = c.cover()
    assert.equal(replacement.image.src, second)
    assert.equal(replacement.skeleton, true)
    replacement.image.onLoad(imageEvent(second))
    assert.equal(c.cover().skeleton, false)
  })
}

test('只跳过离屏的装饰动画，保留图片、替代文本和卡片标题', () => {
  const sub = { title_cn: '合成订阅', cover_url: first, enabled: true }
  const { component: render } = view('components/SubscriptionCard', {}, { props: { sub }, inlineTemplate: true })
  const root = render({ $t: key => key }, [])
  const layer = find(root, node => node.props?.class?.split(' ').includes('[content-visibility:auto]'))
  assert.ok(layer, '骨架装饰层应允许跳过离屏渲染')
  assert.equal(layer.props['aria-hidden'], 'true')
  assert.ok(find(layer, node => node.props?.class?.split(' ').includes('skeleton')))
  assert.equal(find(layer, node => node.type === 'img'), undefined)
  const image = find(root, node => node.type === 'img')
  assert.equal(image.props.loading, 'lazy')
  assert.equal(image.props.alt, sub.title_cn)
  assert.equal(find(layer, node => node.type === 'h3'), undefined)
  assert.ok(find(root, node => node.type === 'h3'))
})

test('同一张已加载的封面改为等价 HTTPS 地址时保持可见', async () => {
  const c = card('//covers.example/series.jpg')
  const initial = c.cover().image
  initial.onLoad(imageEvent(initial.src))
  assert.equal(c.cover().skeleton, false)

  await c.changeCover('https://covers.example/series.jpg')
  const updated = c.cover()
  assert.equal(updated.image.src, initial.src)
  assert.equal(updated.skeleton, false)
  assert.ok(updated.image.class.split(' ').includes('opacity-100'))
})

for (const type of ['load', 'error']) {
  test(`忽略已移除的封面图片迟到的 ${type} 事件`, async () => {
    const c = card(first)
    const old = c.cover().image
    await c.changeCover('')
    assert.equal(c.cover().icon, true)
    await c.changeCover(second)
    const latest = c.cover().image
    const stale = imageEvent(first, false)
    if (type === 'load') old.onLoad(stale)
    else old.onError(stale)

    assert.equal(stale.target.src, first)
    assert.equal(c.cover().skeleton, true)
    assert.ok(c.cover().image.class.split(' ').includes('opacity-0'))
    latest.onLoad(imageEvent(second))
    assert.equal(c.cover().skeleton, false)
  })
}

import {configure} from '@testing-library/react'

// 等畫面出現最久 10 秒（預設 1 秒）。出現就往下走，不會變慢；機器很忙時 1 秒不夠畫完，會把慢當成壞。
// 每條測試的上限在 vite.config.ts 的 testTimeout，要比這個長，紅的時候才看得到是在等哪個元素。
configure({asyncUtilTimeout: 10_000})

// jsdom 沒有的瀏覽器介面，Ark UI 會用到。node 環境的測試不需要。
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
if (typeof window !== 'undefined') {
  globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver
  Element.prototype.scrollIntoView ??= () => {}
  Element.prototype.scrollTo ??= () => {}
  window.scrollTo = () => {}
}

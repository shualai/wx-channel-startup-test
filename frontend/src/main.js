import { createApp } from 'vue'
import App from './App.vue'
import './styles/studio.css'
import { reportUIError } from './api/diagnostics'

window.addEventListener('error', event => { void reportUIError(event.error || event.message, 'window') })
window.addEventListener('unhandledrejection', event => { void reportUIError(event.reason, 'promise') })
const app = createApp(App)
app.config.errorHandler = (error, _instance, info) => {
  console.error(error)
  void reportUIError(error, `vue:${info}`)
}
app.mount('#app')

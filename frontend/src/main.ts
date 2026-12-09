import { mount } from 'svelte'
import './app.css'
import './theme' // sets data-theme before the first paint
import App from './App.svelte'

// `npm run demo` answers backend calls from fixtures (see src/demo).
if (import.meta.env.MODE === 'demo') await import('./demo/transport')

mount(App, { target: document.getElementById('app')! })

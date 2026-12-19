import { mount } from 'svelte';
import './styles/tokens.css';
import './styles/base.css';
import App from './App.svelte';

const target = document.getElementById('app');
if (target) {
  mount(App, { target });
}

// Progressive PWA: register Service Worker only on trusted HTTPS or localhost;
// VPN-First self-signed TLS safely skips SW registration without breaking the App Shell.
if (typeof window !== 'undefined' && 'serviceWorker' in navigator) {
  const isLocal = location.hostname === 'localhost' || location.hostname === '127.0.0.1';
  if (location.protocol === 'https:' || isLocal) {
    window.addEventListener('load', () => {
      navigator.serviceWorker.register('/sw.js').catch(() => {
        // Ignore SecurityError on self-signed VPN-First internal TLS certificates.
      });
    });
  }
}

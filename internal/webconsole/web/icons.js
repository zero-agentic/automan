import { html } from './lib.js';

const paths = {
  phone: () => html`<rect x="6" y="2" width="12" height="20" rx="3"/><path d="M11 18h2"/>`,
  bell: () => html`<path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/>`,
  play: () => html`<polygon points="6 3 20 12 6 21 6 3"/>`,
  chat: () => html`<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>`,
  flow: () => html`<rect x="3" y="3" width="6" height="6" rx="1.5"/><rect x="15" y="15" width="6" height="6" rx="1.5"/><path d="M6 9v3a3 3 0 0 0 3 3h6"/>`,
  clock: () => html`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3 2"/>`,
  db: () => html`<ellipse cx="12" cy="5" rx="8" ry="3"/><path d="M4 5v14c0 1.66 3.58 3 8 3s8-1.34 8-3V5M4 12c0 1.66 3.58 3 8 3s8-1.34 8-3"/>`,
  pulse: () => html`<path d="M3 12h4l3-8 4 16 3-8h4"/>`,
  side: () => html`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M9 4v16"/>`,
  more: () => html`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`,
  reload: () => html`<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>`,
  x: () => html`<path d="M18 6 6 18M6 6l12 12"/>`,
  back: () => html`<path d="M15 18l-6-6 6-6"/>`,
  home: () => html`<circle cx="12" cy="12" r="7"/>`,
  recents: () => html`<rect x="5" y="5" width="14" height="14" rx="2.5"/>`,
  expand: () => html`<path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7"/>`,
  stop: () => html`<rect x="6" y="6" width="12" height="12" rx="2"/>`,
  plus: () => html`<path d="M12 5v14M5 12h14"/>`,
};

export function Icon({ name }) {
  return html`<svg class="ico" viewBox="0 0 24 24" aria-hidden="true">${paths[name]()}</svg>`;
}

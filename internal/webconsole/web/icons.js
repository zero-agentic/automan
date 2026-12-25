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
  up: () => html`<path d="M12 19V5M5.5 11.5 12 5l6.5 6.5"/>`,
  check: () => html`<path d="M5 12.5l4.5 4.5L19 7"/>`,
  attach: () => html`<path d="m20.5 11.5-8.4 8.4a5.5 5.5 0 0 1-7.8-7.8l8.6-8.6a3.7 3.7 0 0 1 5.2 5.2l-8.6 8.6a1.8 1.8 0 0 1-2.6-2.6l7.9-7.9"/>`,
  magic: () => html`<path d="M12 3v4M12 17v4M3 12h4M17 12h4M5.6 5.6l2.5 2.5M15.9 15.9l2.5 2.5M5.6 18.4l2.5-2.5M15.9 8.1l2.5-2.5"/>`,
  bulb: () => html`<path d="M9 17.5h6M10 21h4"/><path d="M8.5 14.5C7 13.3 6 11.5 6 9.5a6 6 0 0 1 12 0c0 2-1 3.8-2.5 5l-.5.5v2.5H9V15z"/>`,
  forbid: () => html`<circle cx="12" cy="12" r="9"/><path d="M5.6 5.6l12.8 12.8"/>`,
  bolt: () => html`<path d="M13 2.5 4.5 13.5H12l-1 8 8.5-11H12z"/>`,
  shield: () => html`<path d="M12 21.5s7.5-3.5 7.5-9.5V5.5L12 2.5 4.5 5.5V12c0 6 7.5 9.5 7.5 9.5z"/>`,
  shieldok: () => html`<path d="M12 21.5s7.5-3.5 7.5-9.5V5.5L12 2.5 4.5 5.5V12c0 6 7.5 9.5 7.5 9.5z"/><path d="m9 12 2.2 2.2L15.5 10"/>`,
  shieldx: () => html`<path d="M12 21.5s7.5-3.5 7.5-9.5V5.5L12 2.5 4.5 5.5V12c0 6 7.5 9.5 7.5 9.5z"/><path d="M12 8v4.5M12 16h.01"/>`,
  eye: () => html`<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z"/><circle cx="12" cy="12" r="3"/>`,
  gauge: () => html`<path d="M4.2 18.5a9 9 0 1 1 15.6 0"/><path d="m12 14 3.5-4.5"/><circle cx="12" cy="14.5" r="1"/>`,
  chevd: () => html`<path d="m7 10 5 5 5-5"/>`,
  pic: () => html`<rect x="3.5" y="4.5" width="17" height="15" rx="2.5"/><circle cx="9" cy="10" r="1.6"/><path d="m20.5 15.5-4.5-4.5-9 8.5"/>`,
  person: () => html`<circle cx="12" cy="8" r="4"/><path d="M4.5 20.5a7.5 7.5 0 0 1 15 0"/>`,
  book: () => html`<path d="M5 18.5v-13A2.5 2.5 0 0 1 7.5 3H19v13.5H7.5A2.5 2.5 0 0 0 5 19a2.5 2.5 0 0 0 2.5 2.5H19"/>`,
};

export function Icon({ name }) {
  return html`<svg class="ico" viewBox="0 0 24 24" aria-hidden="true">${paths[name]()}</svg>`;
}

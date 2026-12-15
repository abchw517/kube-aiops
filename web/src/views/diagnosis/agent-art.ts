const paths: Record<string, string> = {
  star: "M10 3Q11 12 19 13Q11 14 10 22Q9 14 1 13Q9 12 10 3ZM19 1L20 5 24 6 20 7 19 11 18 7 14 6 18 5Z",
  doc: "M14 2H5v20h14V7ZM14 2v6h5M9 12h6m-6 4h6",
  cube: "M12 2 2.5 7v10l9.5 5 9.5-5V7ZM3 7l9 5 9-5m-9 5v10M7 5l9 5",
  history: "M3 11a9 9 0 1 1 2 7M3 5v6h6m3-4v6l4 2",
  refresh: "M3 11a9 9 0 0 1 16-5l2 3M21 4v5h-5m5 4a9 9 0 0 1-16 5l-2-3m0 5v-5h5",
  expand: "M3 9V3h6m6 0h6v6M3 15v6h6m6 0h6v-6",
  shrink: "M3 9h6V3m6 0v6h6M3 15h6v6m6 0v-6h6",
  x: "M5 5l14 14M5 19 19 5",
  plus: "M5 12h14M12 5v14",
  right: "m9 5 7 7-7 7",
  left: "m15 5-7 7 7 7",
  down: "m5 9 7 7 7-7",
  up: "M12 20V4m-7 7 7-7 7 7",
  arrow: "M5 19 19 5M6 5h13v13",
  search: "M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0m-2 6 6 6",
  chat: "M21 11a9 9 0 0 1-12 9l-6 1 1-6a9 9 0 1 1 17-4M8 11h.1m4 0h.1m4 0h.1",
  check: "m4 12 5 5L20 6",
  layers: "M2 7 12 2 22 7 12 12ZM2 12l10 5 10-5M2 17l10 5 10-5",
  stop: "M6 6h12v12H6z",
  copy: "M8 8h12v13H8zM4 16V3h12",
};
export function ic(i: string, n = 17) {
  return `<svg aria-hidden="true" width="${n}" height="${n}" viewBox="0 0 24 24" fill="${["star", "stop"].includes(i) ? "currentColor" : "none"}" stroke="currentColor" stroke-width="${i === "star" ? 0 : 1.75}" stroke-linecap="round" stroke-linejoin="round"><path d="${paths[i]}"/></svg>`;
}
const colors = [
  ["#77caff", "#2360fc"],
  ["#53e5e1", "#099aa8"],
  ["#b89bff", "#7246ef"],
  ["#67c2ff", "#2965ed"],
  ["#ffcc6a", "#f48a13"],
  ["#a4aaff", "#535fd9"],
  ["#a59afe", "#724de4"],
  ["#69bff8", "#2587b9"],
];
export function glyph(i: number, slot = "tile") {
  const [a, b] = colors[i] ?? [],
    f = `url(#da-${slot}-g${i})`;
  return `<svg viewBox="0 0 40 40" width="34" height="34" fill="${f}"><defs><linearGradient id="da-${slot}-g${i}" x2=".75" y2=".95"><stop stop-color="${a}"/><stop offset="1" stop-color="${b}"/></linearGradient></defs>${
    [
      '<rect x="4" y="4" width="26" height="31" rx="6"/><rect x="11" y="2" width="12" height="6" rx="3" fill="#c4e7ff"/><path d="M8 18h5l3-6 3 10 2-4h5" fill="none" stroke="white" stroke-width="2.3" stroke-linejoin="round"/><circle cx="27" cy="26" r="7.7" fill="#e3f6ff" stroke="#3974fc" stroke-width="2.5"/><path d="m33 32 4 4" stroke="#2857e6" stroke-width="4" stroke-linecap="round"/>',
      '<rect x="3" y="5" width="34" height="25" rx="5"/><path d="M8 19h6l4-8 5 13 4-8h5" stroke="white" fill="none" stroke-width="2.6" stroke-linejoin="round" stroke-linecap="round"/><path d="M17 30h6v4h6v3H11v-3h6Z"/>',
      '<path d="M20 2 36 11v18L20 38 4 29V11Z"/><path d="M20 2 36 11 20 20 4 11Z" fill="white" opacity=".22"/><path d="m13 16-5 5 5 5m14-10 5 5-5 5m-5-13-4 16" fill="none" stroke="white" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/>',
      '<path d="m20 3 18 9-18 9-18-9Z"/><path d="m2 20 5-2.5 13 6.4 13-6.4 5 2.5-18 9Z"/><path d="m2 28 5-2.5 13 6.4 13-6.4 5 2.5-18 9Z"/>',
      '<path d="M2 7Q11 5 19 11V36Q12 30 2 32ZM38 7Q29 5 21 11V36Q28 30 38 32Z"/><path d="m7 14 7 2m-7 4 7 2m12-6 7-2m-7 8 7-2" fill="none" stroke="white" stroke-width="2.2" stroke-linecap="round"/>',
      '<rect x="4" y="4" width="14" height="14" rx="4"/><rect x="22" y="4" width="14" height="14" rx="4"/><rect x="4" y="22" width="14" height="14" rx="4"/><path d="M27 22h4v5h5v4h-5v5h-4v-5h-5v-4h5Z"/>',
      '<path d="M15 3Q17 19 33 21Q17 23 15 38Q13 23 0 21Q13 19 15 3M31 1l2 7 7 2-7 2-2 7-2-7-7-2 7-2Z"/>',
      '<path d="M20 2 36 8v13q-1 10-16 17Q5 31 4 21V8Z"/><path d="m12 20 6 6 11-13" fill="none" stroke="white" stroke-width="3"/>',
    ][i]
  }</svg>`;
}

export const mascot = `<svg class="orbit" viewBox="0 0 500 160" preserveAspectRatio="none">${Array.from({ length: 11 }, (_, i) => `<path d="M-10 ${74 + i * 6} C110 ${173 + i * 3} 170 ${82 + i * 7} 290 ${122 + i * 3} S450 ${119 - i * 6} 520 ${96 + i * 4}" stroke="${i % 2 ? "#aac8ff" : "#c8c8ff"}" fill="none" opacity=".35" stroke-width=".8"/>`).join("")}<circle cx="26" cy="63" r="3" fill="#b0d1ff"/><circle cx="452" cy="27" r="4" fill="#cbc8ff"/><path d="m448 115 2 6 6 2-6 2-2 6-2-6-6-2 6-2Z" fill="#9eb2ff"/></svg>

<svg viewBox="0 0 146 130" fill="none" class="bot" aria-hidden="true">
<defs>
<linearGradient id="da-shell" x1=".23" y1="0" x2=".65" y2="1"><stop stop-color="#fff"/><stop offset=".52" stop-color="#f4fbff"/><stop offset=".88" stop-color="#c6deff"/><stop offset="1" stop-color="#90b4fc"/></linearGradient>
<linearGradient id="da-ear" x2=".9" y2=".7"><stop stop-color="#7cdfff"/><stop offset=".43" stop-color="#3189ff"/><stop offset="1" stop-color="#2c42d5"/></linearGradient>
<linearGradient id="da-shield" x2=".1" y2="1"><stop stop-color="#265abe"/><stop offset=".35" stop-color="#102c69"/><stop offset="1" stop-color="#113e9a"/></linearGradient>
<linearGradient id="da-eyes" x2="0" y2="1"><stop stop-color="white"/><stop offset="1" stop-color="#25edff"/></linearGradient>
<filter id="da-glow"><feGaussianBlur stdDeviation="3"/></filter>
</defs>
<ellipse cx="70" cy="121" rx="30" ry="4" fill="#4275ed" opacity=".18" filter="url(#da-glow)"/>
<g transform="rotate(-7 74 65)">
<path d="M53 79Q40 84 43 101Q47 116 69 117Q91 117 95 96Q95 80 83 79Z" fill="url(#da-shell)" stroke="#c8dbff"/>
<ellipse cx="68" cy="86" rx="20" ry="5" fill="#6b93e5"/><path d="M66 91 69 97 76 99 69 102 66 108 63 102 57 99 63 97Z" fill="url(#da-ear)"/>
<ellipse cx="34" cy="93" rx="8" ry="16" transform="rotate(34 34 93)" fill="url(#da-shell)" stroke="#b3cfff"/>
<path d="M94 96Q101 105 113 93Q126 76 114 72Q106 70 100 82Z" fill="url(#da-shell)" stroke="#a1c3ff"/>
<path d="M71 30V15" stroke="#5784f7" stroke-width="4" stroke-linecap="round"/>
<circle cx="71" cy="12" r="6.5" fill="url(#da-ear)" stroke="white" stroke-width="2"/>
<rect x="17" y="41" width="22" height="31" rx="11" fill="url(#da-ear)"/><rect x="101" y="41" width="22" height="31" rx="11" fill="url(#da-ear)"/>
<rect x="25" y="21" width="90" height="65" rx="30" fill="url(#da-shell)" stroke="#a5c8ff" stroke-width="1.2"/>
<path d="M39 34Q50 23 77 25" stroke="white" stroke-width="3" stroke-linecap="round"/>
<rect x="36" y="33" width="71" height="45" rx="21" fill="url(#da-shield)" stroke="#76aefb" stroke-width="2"/>
<path d="M43 49Q49 34 81 37Q50 40 47 56Z" fill="#639bff" opacity=".45"/>
<g fill="#00dfff" filter="url(#da-glow)"><rect x="52" y="46" width="10" height="17" rx="5"/><rect x="82" y="46" width="10" height="17" rx="5"/></g>
<g fill="url(#da-eyes)"><rect x="53" y="46" width="8" height="15" rx="4"/><rect x="83" y="46" width="8" height="15" rx="4"/></g>
<path d="M67 62Q72 68 77 62" stroke="#66faff" stroke-width="2.7" stroke-linecap="round"/>
</g>
<path d="M122 13Q124 25 134 26Q124 28 122 39Q119 28 109 26Q119 24 122 13" fill="#6d8bff"/>
<path d="M23 16Q24 23 31 24Q24 25 23 32Q21 25 15 24Q21 23 23 16" fill="#61c6ff"/>
</svg>`;

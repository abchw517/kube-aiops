import type { Severity } from "../../api/generated.ts";

export function metricIcon(level: Severity | "") {
  const i = level ? ({critical: 1, warning: 2, info: 3} as const)[level] : 0;
  const [a,b,c]=([['#77d4ff','#358cff','#135bdb'],['#ffb4aa','#ff6f75','#ef3d56'],['#ffe590','#ffb437','#f78517'],['#80efee','#27c9c7','#059da9']] as const)[i];
  const x = `url(#art${i})`, y = `url(#edge${i})`;
  const front=[`<g transform="matrix(.95 -.29 0 1 23 24)">
    <rect x="6" width="60" height="48" rx="6" fill="${c}"/>
    <rect width="61" height="48" rx="6" fill="${x}" stroke="white" stroke-width="1.2"/>
    <path d="M10 13h17" stroke="white" stroke-width="3" stroke-linecap="round" opacity=".8"/>
    <path fill="#ccefff" d="M11 27h7v11h-7z"/>
    <path fill="white" d="M26 19h7v19h-7zM41 10h7v28h-7z"/>
    </g>`,
`<g transform="rotate(-8 55 45)">
    <path d="M49 15Q55 5 65 11L96 57Q100 66 90 69H26Z" fill="${y}"/>
    <path d="M46 16Q52 6 59 16L87 58Q92 69 80 70H24Q13 68 19 57Z" fill="${x}" stroke="white" stroke-width="1.2"/>
    <path d="M53 30v16m0 11v.5" stroke="white" stroke-width="6" stroke-linecap="round"/>
    </g>`,
`<g transform="rotate(15 56 45)">
    <circle cx="55" cy="18" r="8" fill="${c}"/>
    <circle cx="56" cy="65" r="10" fill="${c}"/>
    <path d="M22 59Q31 52 31 38C31 7 80 5 80 38Q80 52 89 59L89 64Q57 73 22 64Z" fill="${y}"/>
    <path d="M22 59Q31 52 31 38C31 7 80 5 80 38Q80 52 89 59Q55 68 22 59Z" fill="${x}" stroke="#fff" stroke-width="1"/>
    <path d="M42 35q2-7 8-9" stroke="#fff" opacity=".8" stroke-width="4" fill="none" stroke-linecap="round"/>
    </g>`,
`<g transform="rotate(12 56 42)">
    <ellipse cx="62" cy="40" rx="30" ry="33" fill="${y}"/>
    <ellipse cx="55" cy="40" rx="29" ry="33" fill="${x}" stroke="#fff" stroke-width="1.5"/>
    <path d="M55 24v1m0 12v17" stroke="#fff" stroke-width="7" stroke-linecap="round"/>
    </g>`][i];
  return `<svg class="overview-art" viewBox="0 0 114 96" aria-hidden="true">
    <defs>
    <linearGradient id="art${i}" x2=".75" y2="1">
    <stop stop-color="${a}"/>
    <stop offset=".56" stop-color="${b}"/>
    <stop offset="1" stop-color="${c}"/>
    </linearGradient>
    <linearGradient id="edge${i}" x2=".5" y2="1">
    <stop stop-color="${a}"/>
    <stop offset="1" stop-color="${c}"/>
    </linearGradient>
    </defs>
    <path d="m5 67 51-22 53 22v6L57 96 5 73Z" fill="${x}" opacity=".15"/>
    <path d="m5 67 51-22 53 22-52 23Z" fill="${a}" fill-opacity=".27" stroke="white"/>
    <path d="m13 62 44-19 43 19v6L57 87 13 68Z" fill="${x}" opacity=".32"/>
    <path d="m13 62 44-19 43 19-43 19Z" stroke="white" fill="${a}" fill-opacity=".5"/>
    <ellipse cx="57" cy="64" rx="25" ry="7" fill="${c}" opacity=".13"/>${front}<g fill="${b}" opacity=".65">
    <path d="m96 9 6 4v7l-6 3-6-3v-7Z"/>
    <path d="m12 32 4 2v5l-4 2-4-2v-5Z"/>
    </g>
    <path d="m90 13 6 3 6-3M96 16v7" stroke="white" opacity=".8" fill="none"/>
    <circle cx="102" cy="41" r="2.3" fill="${a}"/>
    </svg>`;
}

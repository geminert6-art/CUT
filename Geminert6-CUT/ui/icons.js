const paths={
 orbit:'<circle cx="12" cy="12" r="3"/><ellipse cx="12" cy="12" rx="10" ry="5.5" transform="rotate(-42 12 12)"/><path d="M17 4h.01"/>',
 bridge:'<path d="M3 17h18M5 17V9m14 8V9M5 9c4 0 4 5 7 5s3-5 7-5M9 11v6m6-6v6"/>',
 undo:'<path d="M4 9h10a6 6 0 0 1 0 12h-3M4 9l5-5M4 9l5 5"/>',
 redo:'<path d="M20 9H10a6 6 0 0 0 0 12h3m7-12-5-5m5 5-5 5"/>',
 play:'<path d="m9 5 11 7-11 7Z" fill="currentColor" stroke="none"/>',
 pause:'<path d="M9 5v14M15 5v14" stroke-width="2.8"/>',
 start:'<path d="M5 5v14m14-14L8 12l11 7Z"/>',end:'<path d="M19 5v14M5 5l11 7-11 7Z"/>',
 back:'<path d="M6 5v14m12-13-9 6 9 6Z"/>',next:'<path d="M18 5v14M6 6l9 6-9 6Z"/>',
 split:'<circle cx="6" cy="6" r="3"/><circle cx="6" cy="18" r="3"/><path d="m8 8 12 12M8 16 20 4"/>',
 video:'<rect x="3" y="5" width="18" height="14" rx="2"/><path d="M7 5v14M17 5v14M3 10h4M17 10h4M3 14h4M17 14h4"/>',
 audio:'<path d="M4 9v6h4l5 4V5L8 9H4m12 0a4 4 0 0 1 0 6m3-9a8 8 0 0 1 0 12"/>',
 mute:'<path d="M4 9v6h4l5 4V5L8 9H4m12 1 5 4m0-4-5 4"/>',
 file:'<path d="M13 3H5v18h14V9Zm0 0v6h6M8 13h8m-8 4h8"/>',download:'<path d="M12 3v12m-5-5 5 5 5-5M5 19h14"/>',
 check:'<path d="m5 12 4 4L19 6"/>',lock:'<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>',
 left:'<path d="m14 6-6 6 6 6"/>',right:'<path d="m10 6 6 6-6 6"/>',plus:'<path d="M12 5v14M5 12h14"/>',
 chevronDown:'<path d="m6 9 6 6 6-6"/>',arrowUpRight:'<path d="M7 17 17 7M7 7h10v10"/>',
 search:'<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 5 5"/>',
 trash:'<path d="M4 7h16M10 11v6m4-6v6M6 7l1 13h10l1-13M9 7V4h6v3"/>',
 folder:'<path d="M3 6h7l2 3h9v11H3Z"/>',close:'<path d="m6 6 12 12M18 6 6 18"/>'
}
export const icon=k=>'<svg viewBox="0 0 24 24" aria-hidden="true">'+(paths[k]||paths.file)+'</svg>'
export function mountIcons(root=document){for(const e of root.querySelectorAll('[data-icon]'))e.innerHTML=icon(e.dataset.icon)}

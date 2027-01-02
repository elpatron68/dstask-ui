package server

// phoneCSS adapts the layout to phones, and the size of the controls to all
// touch screens. Elements with the class "wide" are hidden on phones, those
// with "phone" are only shown there. Lists of tasks become cards. Fields need
// 16px, otherwise iPhones zoom in when one is selected.
const phoneCSS = `@media (max-width:760px),(pointer:coarse){
  button,select,textarea,input:not([type="checkbox"]):not([type="radio"]):not([type="range"]){font-size:16px;min-height:42px;box-sizing:border-box;max-width:100%}
  button{padding:6px 12px}
  input[type="checkbox"]{width:22px;height:22px;vertical-align:middle}
  label:has(input[type="checkbox"]){display:inline-block;padding:8px 2px}
  nav a,nav .undo,nav .menu summary{padding:11px 10px}
  .menu .items{min-width:190px}
  .menu .items a,.menu .items button{padding:11px 12px;min-height:42px}
  .actions .menu summary{padding:10px 14px;font-size:16px}
  a.pill{padding:8px 12px;margin:3px 6px 3px 0}
  .play-station{padding:0 10px}
  .pages label{display:inline-block;margin-left:0 !important}
  .pages a{display:inline-block;padding:10px 6px}
  .hovercard .label{padding:8px}
  details > summary{padding:8px 0}
}
@media (max-width:760px){
  .wide{display:none}
  .phone{display:revert}
  body{margin:10px}
  h2{margin:12px 0}
  pre{overflow-x:auto}
  nav{align-items:stretch;gap:8px 2px}
  nav > a,nav > details{flex:1 1 auto;text-align:center}
  nav > a,nav .menu summary,nav .undo{padding:11px 8px;line-height:20px;white-space:nowrap}
  nav > a.new{flex:3 0 60%;box-sizing:border-box;margin-right:6px;padding:10px 8px} /* always starts the second row */
  nav > form{flex:1 0 auto}
  nav .undo{width:100%}
  nav .menu summary.active-phone{background:var(--accent);color:#fff}
  nav .menu .items{left:auto;right:0;max-height:70vh;overflow:auto}
  td.text{overflow-wrap:anywhere}
  table:not(.tasks) th{width:auto !important}
  form > div input:not([type="checkbox"]):not([type="date"]),details.music input{width:100% !important}
  form > div input[name="project"],form > div input[name="due"]{margin-top:6px}
  details.music > div{margin-left:0}
  .batch-edit:not([hidden]){flex-direction:column;align-items:stretch}
  .batch-edit input,.batch-edit select{width:100%}
  #filterForm{display:flex;flex-wrap:wrap;gap:8px}
  #filterForm input[name="q"]{flex:1 1 0;min-width:0}
  #filterForm > button[aria-expanded="true"]{background:var(--accent);color:#fff;border-color:var(--accent)}
  #filterForm .filters{display:none}
  #filterForm.open .filters{display:flex;flex:1 0 100%;flex-wrap:wrap;align-items:center;gap:4px 8px}
  #filterForm .filters > *{margin-left:0 !important}
  table.tasks,table.tasks td,table.tasks th{font-family:system-ui,-apple-system,Segoe UI,Roboto,Ubuntu,Helvetica,Arial,sans-serif}
  table.tasks,table.tasks tbody{display:block;border:none}
  table.tasks td,table.tasks th{font-size:16px;border:none;padding:2px}
  table.tasks thead tr{display:flex;align-items:center;gap:14px;padding:0 9px 6px}
  table.tasks th{position:static;width:auto !important;background:none;font-size:14px;font-weight:normal}
  table.tasks th a{display:inline-block;padding:8px 0}
  table.tasks th.wide,table.tasks th.act{display:none}
  table.tasks tbody tr{display:flex;flex-wrap:wrap;align-items:center;gap:2px 6px;margin-bottom:8px;padding:8px;border:1px solid var(--border);border-radius:8px}
  table.tasks td{order:2;font-size:14px}
  table.tasks td.sel{order:0;padding:8px 2px}
  table.tasks td.sum{order:1;flex:1 0 calc(100% - 44px);box-sizing:border-box;font-size:16px}
  table.tasks td.act{order:3;flex:1 0 100%;box-sizing:border-box}
  table.tasks td.info,table.tasks td.st-active,table.tasks td.st-paused{display:block}
  table.tasks td:empty{display:none}
  table.tasks .pill{padding:4px 10px;margin:2px 4px 2px 0}
  .actions{gap:8px;margin-top:4px}
  .actions > form{flex:1}
  .actions > form > button{width:100%}
  .hovercard .card{position:fixed;top:auto;left:10px;right:10px;bottom:10px;width:auto;max-width:none}
}
@media (max-width:355px){
  nav > a,nav .menu summary{padding:11px 4px}
}
`

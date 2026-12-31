package server

// navigationScript keeps the music playing while the user changes pages. As
// long as a station plays, links and forms replace only the element #page, so
// that the player and its connection survive. Otherwise, and if anything
// unexpected happens, the browser loads the page as usual.
//
// Scripts inside #page run again for every page: they must not declare global
// let or const variables, nor add listeners to the document.
const navigationScript = `
(function(){
  let pending = null;
  // The page that is shown, to recognize links to a section of it
  const address = ()=> location.pathname + location.search;
  let shown = address();
  const playing = ()=> window.dstaskMusic.isPlaying();

  function show(page){
    document.getElementById('page').replaceWith(page);
    // Scripts from parsed HTML do not run by themselves
    page.querySelectorAll('script').forEach(old=>{
      const s = document.createElement('script');
      s.textContent = old.textContent;
      old.replaceWith(s);
    });
  }

  function showError(text){
    const box = document.createElement('div');
    box.className = 'flash error';
    box.setAttribute('role', 'alert');
    box.textContent = text;
    const page = document.getElementById('page');
    page.removeAttribute('aria-busy');
    page.querySelector('nav').after(box);
    window.scrollTo(0, 0);
  }

  // body: undefined for GET. push: add a history entry, not when going back
  async function load(url, body, push){
    if (pending) pending.abort();
    const request = pending = new AbortController();
    document.getElementById('page').setAttribute('aria-busy', 'true');
    let res, text;
    try {
      res = await fetch(url, { method: body ? 'POST' : 'GET', body: body, credentials: 'same-origin', signal: request.signal });
      text = await res.text();
    } catch(err) {
      if (request.signal.aborted) return;
      if (body) showError('Request failed: ' + err.message); else location.assign(url);
      return;
    }
    if (request.signal.aborted) return;
    const page = new DOMParser().parseFromString(text, 'text/html').getElementById('page');
    if (!page) {
      // Not one of our pages, e.g. a plain error message. Never send a form twice.
      if (body) showError(text.trim() || 'Error ' + res.status); else location.assign(url);
      return;
    }
    // The address of the answer never contains the section
    const target = res.redirected ? res.url : res.url + new URL(url, location.href).hash;
    if (push) history[target === location.href ? 'replaceState' : 'pushState'](null, '', target);
    shown = address();
    show(document.adoptNode(page));
    const section = location.hash && document.getElementById(location.hash.slice(1));
    if (section) section.scrollIntoView(); else if (push) window.scrollTo(0, 0);
  }

  document.addEventListener('click', e=>{
    if (e.defaultPrevented || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || !playing()) return;
    const a = e.target.closest('a[href]');
    if (!a || a.target || a.hasAttribute('download') || a.origin !== location.origin || a.getAttribute('href').startsWith('#')) return;
    e.preventDefault();
    load(a.href, undefined, true);
  });

  document.addEventListener('submit', e=>{
    if (e.defaultPrevented || !playing()) return;
    // Attributes, because fields named "action" or "method" hide the properties
    const form = e.target;
    const url = new URL(form.getAttribute('action') || location.href, location.href);
    if (url.origin !== location.origin || form.getAttribute('target')) return;
    const data = new URLSearchParams(new FormData(form));
    if (e.submitter && e.submitter.name) data.append(e.submitter.name, e.submitter.value);
    e.preventDefault();
    if ((form.getAttribute('method') || 'get').toLowerCase() === 'post') { load(url.href, data, true); return; }
    url.search = data.toString();
    load(url.href, undefined, true);
  });

  window.addEventListener('popstate', ()=>{
    if (address() === shown) return; // only another section of the same page
    if (playing()) load(location.href, undefined, false); else location.reload();
  });
})();
`

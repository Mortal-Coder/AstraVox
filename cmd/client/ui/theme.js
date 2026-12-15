// Apply before loading styles. Theme is separate from audio preferences so
// switching windows never writes a stale copy of the microphone settings.
(() => {
  const key='astraTheme',accentKey='astraAccent';
  const active=()=>localStorage.getItem(key)==='light'?'light':'dark';
  function paint(){
    const theme=active();
    const accent=localStorage.getItem(accentKey)||'mint';
    document.documentElement.dataset.theme=theme;
    document.documentElement.dataset.accent=accent;
    for(const radio of document.querySelectorAll('input[name="accent"]'))radio.checked=radio.value===accent;
    const button=document.getElementById('themeToggle');
    if(button){
      button.title=theme==='dark'?'切换到亮色主题':'切换到暗色主题';
      button.setAttribute('aria-label',button.title);
    }
    for(const radio of document.querySelectorAll('input[name="theme"]'))radio.checked=radio.value===theme;
  }
  function change(value){
    localStorage.setItem(key,value);
    paint();
  }
  paint();
  addEventListener('storage',e=>{if(e.key===key||e.key===accentKey||e.key===null)paint()});
  addEventListener('DOMContentLoaded',()=>{
    paint();
    document.getElementById('themeToggle')?.addEventListener('click',()=>change(active()==='dark'?'light':'dark'));
    for(const radio of document.querySelectorAll('input[name="accent"]')){
      radio.onchange=()=>{if(radio.checked){localStorage.setItem(accentKey,radio.value);paint()}};
    }
    for(const radio of document.querySelectorAll('input[name="theme"]')){
      radio.onchange=()=>{if(radio.checked)change(radio.value)};
    }
  });
})();

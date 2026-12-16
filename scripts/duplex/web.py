"""Linux MiniWoB++ driver. Only rendered content is passed to the agent."""

import base64
import json
import os
import re
import sys
from pathlib import Path
from urllib.parse import unquote, urlsplit

from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import sync_playwright

ROOT = Path(os.environ["ORB_MINIWOB"]).resolve()
VIEW = r"""() => {
  // The completed page is covered by the benchmark's synchronization
  // overlay. Never invent a control or expose reward diagnostics.
  if (WOB_DONE_GLOBAL) return [];
  const task = document.getElementById('query'), items = [];
  const trim = t => (t||'').replace(/\s+/g,' ').trim().slice(0,200);
  // Editors often split the selected run and move one of its endpoints
  // onto an element boundary. Require exact coverage and uniform rendering.
  const selectedStyle = (host, selection, selected) => {
    if (!selected || selection.rangeCount!==1) return;
    const range=selection.getRangeAt(0);
    if (!host.contains(range.commonAncestorContainer)) return;
    const nodes=document.createTreeWalker(host,NodeFilter.SHOW_ALL);
    let covered='', signature, count=0;
    for(let node=nodes.nextNode();node;node=nodes.nextNode()){
      if(++count>160) return;
      if(node.nodeType!==Node.TEXT_NODE || !range.intersectsNode(node)) continue;
      const part=node.data.slice(node===range.startContainer?range.startOffset:0,
                                 node===range.endContainer?range.endOffset:node.length);
      if (!part) continue;
      if (covered.length+part.length>selected.length ||
          !node.parentElement.checkVisibility({checkOpacity:true,checkVisibilityCSS:true})) return;
      covered+=part;
      const style=getComputedStyle(node.parentElement);
      const weight=Number(style.fontWeight)>=700?'bold':style.fontWeight;
      const next='weight:'+weight+' style:'+style.fontStyle+' decoration:'+style.textDecorationLine+' color:'+style.color;
      if (signature && signature!==next) return;
      signature=next;
    }
    if (covered===selected) return signature;
  };
  const add = (e,role,label,value,extra={}) => {
    const r = e.getBoundingClientRect(), x = Math.round(r.x), y = Math.round(r.y);
    const W = Math.round(r.width), H = Math.round(r.height);
    const hit = document.elementFromPoint(x+(W>>1),y+(H>>1));
    if (W<2 || H<2 || !hit || !e.contains(hit) || !e.checkVisibility({checkOpacity:true,checkVisibilityCSS:true})) return;
    const v = value||'';
    const position=e.scrollHeight-e.clientHeight;
    const progress=position>0 && (role==='AXScrollArea'||role==='AXTextArea') ?
        e.scrollTop<=0?'0%':Math.abs(e.scrollTop-position)<1?'100%':
        Math.max(0.1,Math.min(99.9,100*e.scrollTop/position)).toFixed(1)+'%':undefined;
    const icon=role==='AXButton'&&!trim(label)&&!e.matches(':disabled,[aria-disabled=true]');
    if(icon) label='Icon at '+(100*(x+W/2)/innerWidth).toFixed(1)+'%, '+(100*(y+H/2)/innerHeight).toFixed(1)+'%';
    items.push({id:items.length+1,role,label:trim(label)||role,focused:document.activeElement===e,
       visual_only:icon||undefined,scroll_y:progress,...extra,
       read_only:e.readOnly===true || e.matches(':disabled,[aria-readonly="true"]'),
       value:v.length<=120?v:'',truncated:v.length>120,X:x,Y:y,W,H});
  };
  if(task) add(task,'AXStaticText','Exercise: '+task.innerText);
  for(const e of document.querySelectorAll('body *')) {
    if(items.length>=64) break;
    if(e.closest('#query,#reward-display,#sync-task-cover,script,style,option')) continue;
    const t=e.tagName.toLowerCase(), type=e.type;
    // Project only the rendered editing host, never its nested text twice.
    if (e.isContentEditable && e.parentElement?.isContentEditable) continue;
    if (type==='hidden'||type==='password') continue;
    const label=e.getAttribute('aria-label')||e.title||e.placeholder||e.alt;
    if (type==='range'||e.getAttribute('role')==='slider') {
      const now=e.getAttribute('aria-valuenow')||e.value||'';
      add(e,'AXSlider',label||'Slider',String(now));
      continue;
    }
    if(t==='textarea'||e.isContentEditable) {
      const rich=t!=='textarea', value=rich?e.innerText:e.value;
      const canSelect=document.activeElement===e && value.length<=120 &&
         !e.matches(':disabled,[readonly],[aria-readonly=true]') &&
         (!rich || (!value.includes('\n') && !e.querySelector('[contenteditable=false],input,select,textarea,img,iframe')));
      const selection=rich && canSelect && document.getSelection();
      const selected=canSelect && (rich?selection?.toString():value.slice(e.selectionStart,e.selectionEnd));
      const selection_style=selection && selected && value.includes(selected)?
            selectedStyle(e,selection,selected):undefined;
      add(e,'AXTextArea',label||e.labels?.[0]?.innerText||'Text area',value,
          {insert_only:rich||undefined,range_editable:canSelect||undefined,
           selection_style,selected_text:selected && value.includes(selected)?selected:undefined});
      continue;
    }
    if (t==='input') {
      if (['checkbox','radio'].includes(type)) {
        add(e,'AXCheckBox',(e.checked?'Checked ':'Unchecked ')+(label||e.labels?.[0]?.innerText||''));
      } else if(['button','submit','reset'].includes(type)) add(e,'AXButton',e.value);
      else if(['text','number','email','search','tel','url'].includes(type)) add(e,'AXTextField',label||e.labels?.[0]?.innerText||type,e.value);
      else add(e,'AXControl',type+' '+e.value);
      continue;
    }
    if(t==='select'){add(e,'AXPopUpButton',e.selectedOptions[0]?.text||'Select');continue;}
    if(t==='button' && e.hasAttribute('aria-pressed') && (e.innerText.trim()||label)) {
      const pressed=e.getAttribute('aria-pressed');
      add(e,'AXToggleButton',e.innerText||label,pressed==='true'?'on':pressed==='false'?'off':'mixed');
      continue;
    }
    if(['button','a'].includes(t)) {add(e,t==='a'?'AXLink':'AXButton',e.innerText||label);continue;}
    if(e.closest('button,a')) continue;
    const style=getComputedStyle(e);
    const icon=style.content.match(/\/([^/"]+)\.(?:png|gif|svg)/i)?.[1];
    const txt=Array.from(e.childNodes).filter(n=>n.nodeType===3).map(n=>n.textContent).join(' ').trim();
    if(['circle','rect','polygon','path','ellipse'].includes(t)) add(e,'AXImage',t+' '+style.fill);
    else if (txt || label || icon || t==='img') add(e, style.cursor==='pointer'?'AXButton':'AXStaticText',label||txt||icon||'Image');
    else if(t==='canvas') add(e,'AXImage','Canvas');
    else if(e.childElementCount===0 && style.cursor==='pointer') add(e,'AXButton',style.backgroundColor);
    else if(e.scrollHeight>e.clientHeight+4 && /auto|scroll/.test(style.overflowY)) {
      const percent = Math.round(100*e.scrollTop/(e.scrollHeight-e.clientHeight));
      add(e,'AXScrollArea','Scrollable area',percent+'%');
    }
  }
  return items;
}"""


def select_span(before, old, replacement=None):
    # Read through the active control only. Never write the DOM or use
    # editor internals. Count Unicode scalars and verify what the browser
    # actually selected before typing, including after grapheme motion.
    if (
        not old
        or len(before) > 120
        or before.find(old) < 0
        or before.find(old) != before.rfind(old)
    ):
        raise ValueError("ambiguous selection")

    # Two editors can have the same value and selected text. Keep the
    # original element across the key sequence to catch focus changes.
    editor = page.evaluate_handle("document.activeElement")

    def field():
        return editor.evaluate("""e => {
          if(!e || e!==document.activeElement || !e.isConnected ||
             e.matches(':disabled,[readonly],[aria-readonly=true]')) return null;
          if(e.matches('textarea')) return [e.value,e.value.slice(e.selectionStart,e.selectionEnd)];
          if(e.isContentEditable && !e.querySelector('[contenteditable=false],input,select,textarea,img,iframe')) {
            const s=document.getSelection();
            if (s && e.contains(s.anchorNode) && e.contains(s.focusNode)) return [e.innerText,s.toString()];
          }
          return null;
        }""")

    try:
        state = field()
        if not state or state[0] != before:
            raise ValueError("editor changed")
        page.keyboard.press("Control+Home")
        for _ in range(before.index(old)):
            page.keyboard.press("ArrowRight")
        for _ in old:
            page.keyboard.press("Shift+ArrowRight")
        if field() != [before, old]:
            raise ValueError("selection not confirmed")
        if replacement is not None:
            page.keyboard.insert_text(replacement)
    finally:
        editor.dispose()


def picture_allowed():
    return os.getenv("ORB_BROWSER_VIEW") == "pixels" and page.evaluate(
        """() => !WOB_DONE_GLOBAL && !document.querySelector('input[type=password]')"""
    )


def run(q):
    global page, budget
    if q["op"] == "start":
        if page:
            page.close()
        assert re.fullmatch("[a-z0-9-]+", q["task"])
        page = browser.new_page(
            viewport={"width": 500, "height": 400},
            offline=True,
            device_scale_factor=2 if os.getenv("ORB_BROWSER_VIEW") else 1,
        )
        page.set_default_timeout(4000)

        def fixture(route):
            url = urlsplit(route.request.url)
            file = (ROOT.parent / unquote(url.path).lstrip("/")).resolve()
            if (
                url.hostname == "localhost"
                and file.is_relative_to(ROOT.parent)
                and file.is_file()
            ):
                route.fulfill(path=file)
            else:
                route.abort()

        page.route("**/*", fixture)
        page.goto("http://localhost/miniwob/" + q["task"] + ".html")
        budget = page.evaluate("core.EPISODE_MAX_TIME")
        page.evaluate(
            """seed => {
            Math.seedrandom(seed); core.setDataMode("test");
            core.EPISODE_MAX_TIME=60000; core.startEpisodeReal();
        }""",
            q["seed"],
        )
        page.wait_for_function("WOB_TASK_READY")
        return {"budget": budget}
    if q["op"] == "score":
        return page.evaluate(
            "() => ({done:WOB_DONE_GLOBAL,raw:WOB_RAW_REWARD_GLOBAL,elapsed:Date.now()-core.ept0})"
        )
    if q["op"] == "preview":
        if not picture_allowed():
            return {}
        # Never show benchmark diagnostics, passwords, or a terminal page.
        image = page.screenshot(
            type="jpeg",
            quality=92,
            timeout=1000,
            mask=[
                page.locator(
                    "#reward-display:visible, #sync-task-cover:visible, input[type=password]:visible"
                )
            ],
            mask_color="#fff",
        )
        if not picture_allowed():
            return {}
        return {"image": base64.b64encode(image).decode("ascii")}
    if q["op"] == "read":
        return {"items": page.evaluate(VIEW)}
    if page.evaluate("WOB_DONE_GLOBAL"):
        raise ValueError("episode ended")
    op = q["op"]
    if op == "click":
        page.mouse.click(*q["at"])
    elif op == "double_click":
        page.mouse.dblclick(*q["at"])
    elif op == "right_click":
        page.mouse.click(*q["at"], button="right")
    elif op == "drag":
        page.mouse.move(*q["at"])
        page.mouse.down()
        page.mouse.move(*q["to"], steps=18)
        page.mouse.up()
    elif op.startswith("scroll_"):
        page.mouse.move(*q["at"])
        page.mouse.wheel(0, q["dy"])
    elif op == "select_text" or op == "replace" and "before" in q:
        select_span(q["before"], q["old"], q["text"] if op == "replace" else None)
    elif op in ("type", "replace"):
        if not page.evaluate(
            """op => {
               const e=document.activeElement;
               if (e.matches(':disabled,[readonly],[aria-readonly=true]')) return false;
               return e.matches('input:not([type=password]),textarea') ||
                     (op==='type' && e.isContentEditable && !e.innerText.trim());
            }""",
            op,
        ):
            raise ValueError("field unavailable")
        if op == "replace":
            page.keyboard.press("Control+a")
        page.keyboard.insert_text(q["text"])
    elif op == "key":
        page.keyboard.press(
            {
                "tab": "Tab",
                "shift_tab": "Shift+Tab",
                "left": "ArrowLeft",
                "right": "ArrowRight",
                "down": "ArrowDown",
                "up": "ArrowUp",
                "return": "Enter",
                "space": "Space",
                "escape": "Escape",
                "home": "Home",
                "end": "End",
                "document_start": "Control+Home",
                "document_end": "Control+End",
                "page_up": "PageUp",
                "page_down": "PageDown",
                "control_left": "Control+ArrowLeft",
                "control_right": "Control+ArrowRight",
                "undo": "Control+z",
            }[q["key"]]
        )
    else:
        raise ValueError("unsupported")
    return {}


def main(p):
    global page, browser
    browser = p.chromium.launch(
        executable_path=os.getenv("CHROMIUM", "/usr/bin/chromium"), headless=True
    )
    page = None
    for line in sys.stdin:
        try:
            result = run(json.loads(line))
        except (
            PlaywrightError,
            ValueError,
            KeyError,
            TypeError,
            AssertionError,
            OSError,
        ) as ex:
            print(str(ex)[:400], file=sys.stderr)
            result = {"error": type(ex).__name__}
        print(json.dumps(result), flush=True)
    browser.close()


if __name__ == "__main__":
    with sync_playwright() as p:
        main(p)

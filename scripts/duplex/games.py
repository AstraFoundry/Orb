"""Two public solo games. Expose board observations and bounded controls only."""

import json
import os
import sys
from urllib.parse import urlsplit

from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import sync_playwright

urls = {
    "2048": "https://ovolve.github.io/2048-AI/",
    "tic": "https://www.mathsisfun.com/games/tic-tac-toe.html",
}
game = sys.argv[1]
url = urls[game]


def snapshot():
    if game == "2048":
        return page.evaluate(r"""()=>{
  let board=Array(16).fill(0)
  for(const e of document.querySelectorAll('.tile')){
   const [_,x,y]=e.className.match(/tile-position-(\d+)-(\d+)/)
   let i=x-1+4*(y-1);board[i]=Math.max(board[i],Number(e.innerText))
  }
  return 'Score '+parseInt(document.querySelector('.score-container').innerText)+' rows '+[0,4,8,12].map(i=>board.slice(i,i+4).join(' ')).join(' / ')
  }""")
    cells = frame.locator("#board canvas").evaluate_all("""els=>els.map(e=>{
 const d=e.getContext('2d').getImageData(8,8,54,54).data
 let r=0,b=0
 for(let i=0;i<d.length;i+=4){if(d[i+1]<70){r+=d[i]>d[i+2];b+=d[i]<d[i+2]}}
 return r>40?'X':b>40?'O':'.'
 })""")
    assert len(cells) == 9
    return (
        frame.locator("#msg").inner_text()
        + " "
        + "/".join("".join(cells[y::3]) for y in range(3))
    )


def handle(q):
    s = snapshot()
    if q["op"] == "read":
        items = [
            {
                "id": 1,
                "role": "AXStaticText",
                "label": s,
                "X": 0,
                "Y": 0,
                "W": 400,
                "H": 25,
            }
        ]
        if game == "tic" and ("Turn" in s or "Player X" in s):
            fixed = os.getenv("ORB_FIXED_CELLS") == "1"
            if fixed:
                items = []
            for i, c in enumerate(s.split()[-1].replace("/", "")):
                if fixed or c == ".":
                    items.append(
                        {
                            "id": len(items) + 1,
                            "role": "AXButton" if c == "." else "AXStaticText",
                            "label": (
                                "square " + str(i + 1)
                                if c == "."
                                else f"{c} at {i + 1}"
                            ),
                            "X": 100 * (i % 3),
                            "Y": 40 + 100 * (i // 3),
                            "W": 80,
                            "H": 80,
                        }
                    )
            if fixed:
                items.append(
                    {
                        "id": 10,
                        "role": "AXStaticText",
                        "label": s,
                        "X": 0,
                        "Y": 0,
                        "W": 400,
                        "H": 25,
                    }
                )
        return {"text": s, "items": items}
    if (
        game == "2048"
        and q["op"] == "key"
        and q["key"] in ["left", "right", "up", "down"]
    ):
        page.keyboard.press("Arrow" + q["key"].title())
        page.wait_for_timeout(320)
    elif game == "tic" and q["op"] == "click":
        i = q["target"] - 1
        assert (
            0 <= i < 9
            and s.split()[-1].replace("/", "")[i] == "."
            and ("X's Turn" in s or "Player X" in s)
        )
        frame.locator("#board canvas").nth(i // 3 + 3 * (i % 3)).click()
        page.mouse.move(0, 0)
        page.wait_for_timeout(1350)
    else:
        raise ValueError("unsupported action")
    return {"text": snapshot()}


with sync_playwright() as p:
    browser = p.chromium.launch(
        executable_path=os.getenv("CHROMIUM", "/usr/bin/chromium")
    )
    page = browser.new_page(service_workers="block")
    page.route(
        "**/*",
        lambda route: (
            route.continue_()
            if urlsplit(route.request.url).hostname == urlsplit(url).hostname
            and route.request.method == "GET"
            else route.abort()
        ),
    )
    page.goto(url, wait_until="domcontentloaded", timeout=30000)
    page.set_default_timeout(6000)
    if game == "tic":
        page.wait_for_timeout(1800)
        frame = next(f for f in page.frames if f.locator("#playerType0").count())
        frame.locator("#playerType0").select_option(index=2)
        frame.locator("#optPop button").first.click()
        page.wait_for_timeout(1600)
    else:
        page.wait_for_selector(".tile")
    for line in sys.stdin:
        try:
            result = handle(json.loads(line))
        except (
            PlaywrightError,
            ValueError,
            LookupError,
            TypeError,
            AttributeError,
        ) as e:
            result = {"error": type(e).__name__}
        print(json.dumps(result), flush=True)
    browser.close()

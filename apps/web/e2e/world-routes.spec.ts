import {expectNoLayoutDefects} from "./support/layout";
import {test, expect, fid} from "./support/journey";

const world = "/c/" + fid + "/world";
const place = "s/fixture-world/place/" + fid + "-shop";
const pages = [
  ["/scene", "当前场景"], ["/place/" + fid + "-shop", "地点详情"],
  ["/events", "世界事件"], ["/event/" + fid + "-world-event-1", "世界事件详情"],
  ["/settings", "世界事件设置"], ["/items", "世界物品目录"],
  ["/items/" + fid + "-world-item", "世界物品详情"],
  ["s/fixture-world/edit", "编辑世界"], ["s/fixture-world/place/new", "添加地点"],
  [place + "/edit", "编辑地点"], [place + "/history", "地点修订历史"],
];

for (const width of [375,768,1024,1280,1440]) {
  test("世界子页布局 " + width, {tag:"@world-routes"}, async ({app,page})=>{
    await page.setViewportSize({width,height:900});
    let baseline;
    for (const [suffix,title] of pages) {
      await app.open(world+suffix);
      const heading = page.locator("[data-ui-page] > .replica-page-heading");
      await expect(heading.locator("h1")).toHaveText(title);
      const geometry = await heading.evaluate(el=>{
        const rect=el.getBoundingClientRect(), style=getComputedStyle(el);
        const title=el.querySelector("h1")!;
        return [rect.height,rect.bottom,style.paddingLeft,style.paddingRight,getComputedStyle(title).fontSize];
      });
      baseline ??= geometry;
      expect(geometry).toEqual(baseline);
      if(width<=768) expect(geometry[0]).toBeLessThanOrEqual(48);
      expect(await page.evaluate(()=>document.documentElement.scrollWidth<=document.documentElement.clientWidth)).toBe(true);
      const dialog = page.getByRole("dialog").last();
      await expectNoLayoutDefects(page, await dialog.isVisible() ? dialog : page.locator(".workspace-page"), {minTarget:width<=768?44:32});
    }
  });
}

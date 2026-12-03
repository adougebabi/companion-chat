import assert from 'node:assert/strict';
import test from 'node:test';
import {JSDOM} from 'jsdom';
import {workspaceScrollOwner,resetWorkspaceScroll} from '../src/approved-ui/page-scroll.mjs';

test('management navigation resets the current responsive scroll owner without touching the other reading frame',()=>{
  for(const kind of ['replica-management-main','replica-data-main']){
    const dom=new JSDOM(`<main class="workspace-page replica-page--managed" style="overflow-y:hidden"><div class="${kind}" style="overflow-y:auto"></div></main>`);
    try{
      const root=dom.window.document.querySelector('main'),pane=root.firstElementChild,calls=[];
      root.scrollTo=value=>calls.push(['page',value]);pane.scrollTo=value=>calls.push(['pane',value]);
      assert.equal(workspaceScrollOwner(root),pane);
      resetWorkspaceScroll(root);
      root.style.overflowY='auto';pane.style.overflowY='visible';
      assert.equal(workspaceScrollOwner(root),root,'phone reading position belongs to the whole page');
      resetWorkspaceScroll(root);
      root.style.overflowY='hidden';pane.style.overflowY='auto';
      assert.equal(workspaceScrollOwner(root),pane,'resizing back uses the wide-screen pane again');
      resetWorkspaceScroll(root);
      assert.deepEqual(calls.map(([owner])=>owner),['pane','page','pane']);
      assert.ok(calls.every(([,value])=>value.top===0&&value.left===0));
    }finally{dom.window.close();}
  }
});

test('ordinary pages own scrolling and a management page awaiting its async pane keeps restoration pending',()=>{
  const dom=new JSDOM('<main class="workspace-page" style="overflow-y:auto"><div class="replica-management-main"></div></main>');
  try{
    const root=dom.window.document.querySelector('main');
    assert.equal(workspaceScrollOwner(null),null);
    assert.equal(workspaceScrollOwner(root),root);
    root.classList.add('replica-page--managed');root.style.overflowY='hidden';root.replaceChildren();
    assert.equal(workspaceScrollOwner(root),null);
    root.append(dom.window.document.createElement('div'));root.firstElementChild.className='replica-management-main';
    assert.equal(workspaceScrollOwner(root),root.firstElementChild,'the saved position can be restored once the real pane arrives');
  }finally{dom.window.close();}
});

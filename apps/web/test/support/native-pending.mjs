import {assertBusinessRecordMoved} from './diagnostic-record.mjs';
import assert from 'node:assert/strict';
import {fileURLToPath} from 'node:url';
import {proxy,snapshot,subscribe} from 'valtio/vanilla';
import {createServer} from './module-server.mjs';
import {React,installDOM,mountReact} from '../helpers/react-dom.mjs';
import {approvedRoute} from '../../src/approved-ui/routing.mjs';

export async function nativePending(t,{groups=[],characters={},hash='#/diag/pending',pending,preferences}={}){
 const env=installDOM();
 const vite=await createServer({root:fileURLToPath(new URL('../../',import.meta.url)),envFile:false,appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
 const {default:Inbox}=await vite.ssrLoadModule('/src/react-app/pages/InboxPage.jsx');
 const state=proxy({session:{actorId:'pending-native-owner'},characters:Array.isArray(characters)?characters:Object.values(characters),selectedId:'',notificationCount:{count:0}}),calls=[];
 const api={notifications:async(cursor,unread,fid)=>{calls.push(['notifications',cursor,unread,fid]);return {items:[],next_cursor:'',as_of:'2026-11-30T00:00:00Z'};},pending:async(fid,kind,cursor)=>{calls.push(['pending',fid,kind,cursor]);return pending?pending(fid,kind,cursor):{groups:kind?groups.filter(group=>group.kind===kind):groups};}};
 const w={state,current:{value:{}},subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),isCurrent:()=>true,client:{},services:{operationsClient:api},
  refreshNotificationCount:async()=>{},markNotificationRead:async()=>{},markAllNotificationsRead:async()=>{},
  navigatePath:path=>{calls.push(['navigate',path]);location.hash='#'+path;},navigate:page=>calls.push(['page',page])};
 function RoutedInbox(){
  const initialized=React.useRef(false);
  if(!initialized.current){initialized.current=true;history.replaceState(null,'',hash);sessionStorage.clear();if(preferences)sessionStorage.setItem('fluctlight:management-view:pending-native-owner:inbox',JSON.stringify(preferences));}
  return React.createElement(Inbox);
 }
 const view=await mountReact(vite,RoutedInbox,{workspace:w});
 t.after(async()=>{await view.dispose();await vite.close();env.restore();});
 return {view,host:view.host,w,calls,route:approvedRoute(hash)};
}

export const pendingButton=(root,label)=>[...root.querySelectorAll('button')].find(node=>node.textContent.trim()===label);

export async function assertNativePendingDownload(t,view,row,item){assertBusinessRecordMoved(row,item);}

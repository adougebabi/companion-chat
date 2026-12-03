import {createHash} from 'node:crypto';
import {JOURNEYS} from '../journeys/catalog.mjs';
export const journeyCatalogDigest=()=>createHash('sha256').update(JSON.stringify(JOURNEYS)).digest('hex');

// Count executed outcomes, never test-file presence or route visits. Both
// required presentations must pass every primary journey in the catalogue.
export function journeyCoverage(report,{head,projects=['phone-390','desktop-1440']}={}){
  const missing=[],seen=new Map(),metadata=report.config?.metadata;
  if(metadata?.explorationOnly)return {status:'unverified',missing:['exploratory reuse of a product build is not final acceptance evidence']};
  if(metadata?.journeyCatalogDigest!==journeyCatalogDigest())return {status:'unverified',missing:['journey catalogue differs from the executed report']};
  if(head&&metadata?.gitHead!==head)return {status:'unverified',missing:['Git HEAD differs from the executed report']};
  function walk(suite){
    for(const spec of suite.specs||[]){const id=spec.title.match(/^journey ([a-z0-9_-]+):/)?.[1];if(!id)continue;
      for(const test of spec.tests||[]){const results=test.results||[],key=test.projectName+':'+id;seen.set(key,(seen.get(key)??true)&&results.length>0&&results.every(result=>result.status==='passed'));}
    }
    for(const child of suite.suites||[])walk(child);
  }
  for(const suite of report.suites||[])walk(suite);
  for(const entry of JOURNEYS)for(const project of projects)if(seen.get(project+':'+entry.id)!==true)missing.push(project+':'+entry.id);
  return {status:missing.length?'unverified':'pass',required:JOURNEYS.length*projects.length,missing};
}

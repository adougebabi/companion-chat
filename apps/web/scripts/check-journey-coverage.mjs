import {readFileSync} from 'node:fs';
import {execFileSync} from 'node:child_process';
import {fileURLToPath} from 'node:url';
import {journeyCoverage} from '../e2e/support/journey-coverage.mjs';
const web=fileURLToPath(new URL('../',import.meta.url));
const report=process.argv[2]||fileURLToPath(new URL('../test-results/ui-gate-report.json',import.meta.url));
const result=journeyCoverage(JSON.parse(readFileSync(report,'utf8')),{head:execFileSync('git',['rev-parse','HEAD'],{cwd:web,encoding:'utf8'}).trim()});
console.log(JSON.stringify(result,null,2));process.exit(result.status==='pass'?0:2);

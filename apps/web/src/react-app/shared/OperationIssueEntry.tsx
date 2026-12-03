import {Button} from '@/components/ui/button';

/** Workspace-wide recovery is reached from the diagnostics workspace. */
export default function OperationIssueEntry(){
 return <Button asChild variant="outline"><a data-technical-entry="diagnostics-recovery" href="#/diag/recovery">操作排查记录</a></Button>;
}

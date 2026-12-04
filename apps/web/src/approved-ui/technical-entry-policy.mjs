/** Real business layout positions, with shared consumers expanded. Diagnostic-area readers are outside this count. */
export const businessTechnicalEntries = [
 {id:'local-creation-rescue',file:'src/react-app/pages/LibraryPage.jsx',component:'CreationRecoveryFeedback',trigger:'本机创建记录损坏且已取得待修复原记录',data:'待修复本机创建记录；不清除、不重提',returnTo:'留在角色库'},
 {id:'local-creation-rescue',file:'src/react-app/pages/CharacterWizardPage.jsx',component:'CreationRecoveryFeedback',trigger:'创建恢复被损坏记录阻断且有待修复原记录',data:'待修复本机创建记录；不清除、不重提',returnTo:'留在创建恢复页'},
];
// Selected record readers only. Names such as Inbox do not establish a diagnostic boundary.
export const diagnosticReaderOwners = {
 'src/react-app/shared/JsonDetails.tsx':['JsonDetails'],
 'src/react-app/pages/TaskDetailPage.tsx':['TaskDetailPage'],
 'src/react-app/shared/TaskExecutionResults.tsx':['TaskExecutionResults','TaskLifecycle'],
 'src/react-app/shared/TaskFailureDiagnosis.tsx':['TaskFailureDiagnosis'],
 'src/react-app/shared/WorkflowRecovery.tsx':['WorkflowRecovery'],
 'src/react-app/shared/ServiceDiagnostics.tsx':['ServiceDiagnostics'],
 'src/react-app/shared/DiagnosticRecordView.tsx':['DiagnosticRecordView'],
};

// A task reader is a diagnostic reader only at an explicitly diagnostic
// consumer. An embedded task in Inbox remains a business surface.
export const taskViewConsumers=[
 {component:'TaskDetailPage',file:'src/react-app/pages/InboxPage.jsx',attribute:'surface',value:'business'},
 {component:'TaskDetailPage',file:'src/react-app/pages/DomainPage.tsx',attribute:'surface',value:'diagnostic'},
 {component:'TaskDetailPage',file:'src/react-app/shared/TaskRecordDialog.tsx',attribute:'surface',binding:'surface'},
 {component:'TaskRecordDialog',file:'src/react-app/shared/DiagnosticsWorkspace.jsx',attribute:'surface',value:'diagnostic'},
 {component:'WorkflowRecovery',file:'src/react-app/pages/DomainPage.tsx',attribute:'surface',value:'diagnostic'},
 {component:'WorkflowRecovery',file:'src/react-app/pages/TaskDetailPage.tsx',attribute:'surface',binding:'surface'},
 {component:'TaskLifecycle',file:'src/react-app/pages/TaskDetailPage.tsx',attribute:'diagnostic',binding:'diagnostic'},
 {component:'TaskExecutionResults',file:'src/react-app/pages/TaskDetailPage.tsx',gatedBy:'diagnostic'},
];

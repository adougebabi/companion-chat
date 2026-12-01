/** A selected record has one unchanged JSON export, with a controlled filename. */
export function diagnosticRecordExport(record){
 const text=JSON.stringify(record,null,2);
 return {text,filename:'diagnostic-record.json',href:'data:application/json;charset=utf-8,'+encodeURIComponent(text)};
}

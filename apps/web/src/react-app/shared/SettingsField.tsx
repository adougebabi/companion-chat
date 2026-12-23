import {Field,FieldLabel,FieldSet,FieldLegend,FieldGroup,FieldError} from '@/components/ui/field';
import { useId } from "react";
import {Slider} from '@/components/ui/slider';
import {Input} from '@/components/ui/input';
import {FormField} from '@/components/patterns';
import { FieldInput, ChoiceSelect, Textarea, Label } from "../controls";
import { autonomyActionChoices,configurationChoiceLabel,configurationPoints } from "@/v3/proto/components/configuration-fields.js";
export default function SettingsField({ field }: any) {
  const id = useId();
  const hint=field._definition?.hint,validationId=field.validationError?id+'-error':undefined,hintId=hint?id+'-hint':undefined,describedBy=[validationId,hintId].filter(Boolean).join(' ')||undefined,identity=JSON.stringify([field._settingKey,field._key]);
  const update=(value:any)=>{field.value=value;field.validationError='';};
  const ValueControl=field.type==='number'?Input:FieldInput;
  const range=field.type==='number'&&((field._settingKey==='conversation.reply'&&['temperature','top_p'].includes(field._key))||(field._settingKey==='system_one'&&['min_probability','min_margin'].includes(field._key)));
  if(range)return <Field data-setting-field={identity} data-invalid={!!field.validationError} className="settings-range"><div className="settings-range-head"><FieldLabel htmlFor={id}>{field.label}</FieldLabel><Input id={id} aria-label={field.label+'精确值'} type="number" min={field.min} max={field.max} step="any" value={field.value} placeholder="未设置" aria-invalid={!!field.validationError} aria-describedby={describedBy} onChange={event=>update(event.target.value===''?'':Number(event.target.value))}/></div><Slider aria-label={field.label} min={field.min} max={field.max} step={0.01} value={[field.value===''?field.min:Number(field.value)]} onValueChange={([value])=>update(value)}/>{field.validationError&&<FieldError id={validationId} data-feedback-kind="error">{field.validationError}</FieldError>}</Field>;
  if(field.type==='secret'){
   // Never echo a saved credential: show only configured/unconfigured, accept a
   // replacement, or an explicit clear (mutually exclusive, checked on save).
   const statusId=id+'-status',secretDescribedBy=[statusId,describedBy].filter(Boolean).join(' ');
   return <Field data-setting-field={identity} data-invalid={!!field.validationError} className="min-w-0">
    <FieldLabel htmlFor={id}>{field.label}</FieldLabel>
    <FieldInput id={id} type="password" autoComplete="new-password" aria-label={field.label} aria-invalid={!!field.validationError} aria-describedby={secretDescribedBy} placeholder={field.configured?'留空保留已保存的令牌':'可选：服务需要授权时填写'} value={field.value} disabled={!!field.clear} onChange={(event:any)=>update(event.target.value)}/>
    <p id={statusId} className="settings-field-hint" data-secret-status={field.configured?'configured':'unconfigured'}>{field.configured?'已配置':'未配置'}{field.clear?' · 保存后清除':field.value?' · 保存后替换':''}</p>
    {field.configured&&<Field orientation="horizontal"><FieldInput id={id+'-clear'} type="checkbox" aria-label="清除已保存的令牌" checked={!!field.clear} onChange={(event:any)=>{field.clear=event.target.checked;if(event.target.checked)field.value='';field.validationError='';}}/><FieldLabel htmlFor={id+'-clear'}>清除已保存的令牌</FieldLabel></Field>}
    {hint&&<p id={hintId} className="settings-field-hint">{hint}</p>}
    {field.validationError&&<FieldError id={validationId} data-feedback-kind="error">{field.validationError}</FieldError>}
   </Field>;
  }
  if(field.type==="boolean-map"){const values=field.value&&typeof field.value==='object'&&!Array.isArray(field.value)?field.value:{};return <FieldSet data-setting-field={identity} aria-invalid={!!field.validationError} aria-describedby={describedBy} className="full-field"><FieldLegend>{field.label}</FieldLegend><p className="text-sm text-muted-foreground">选择允许辅助判断的场景；世界事件审核关闭或不可用时，候选事件不会进入可执行事件库。</p><FieldGroup className="grid gap-3 sm:grid-cols-2">{[...new Set([...configurationPoints,...Object.keys(values)])].map((key,index)=><Field key={key} orientation="horizontal"><FieldInput id={id+index} type="checkbox" checked={values[key]??true} onChange={(event:any)=>update({...(typeof field.value==='object'?values:Object.fromEntries(configurationPoints.map(point=>[point,true]))),[key]:event.target.checked})}/><FieldLabel htmlFor={id+index}>{configurationChoiceLabel(key)}</FieldLabel></Field>)}</FieldGroup>{field.validationError&&<FieldError id={validationId} data-feedback-kind="error">{field.validationError}</FieldError>}</FieldSet>;}
  if (field.type === "action-types") {
    const choices = new Map<string, string>(
      autonomyActionChoices as [string, string][],
    );
    for (const value of Array.isArray(field.value) ? field.value : [])
      if (!choices.has(value)) choices.set(value, value);
    return (
      <FieldSet data-setting-field={identity} aria-invalid={!!field.validationError} aria-describedby={describedBy} className="action-type-field">
        <FieldLegend>{field.label}</FieldLegend><FieldGroup>
        {[...choices].map(([value, label], index) => (
          <Label key={value} htmlFor={`${id}-${index}`} className="check-field">
            <FieldInput
              id={`${id}-${index}`}
              type="checkbox"
              checked={
                Array.isArray(field.value) && field.value.includes(value)
              }
              onChange={(event) => {
                const values = new Set(
                  Array.isArray(field.value) ? field.value : [],
                );
                if (event.target.checked) values.add(value);
                else values.delete(value);
                update([...values]);
              }}
            />
            {label}
          </Label>
        ))}
      </FieldGroup>{field.validationError&&<FieldError id={validationId} data-feedback-kind="error">{field.validationError}</FieldError>}</FieldSet>
    );
  }
  if (field.type === "checkbox") return <div data-setting-field={identity} data-invalid={!!field.validationError} className="min-w-0">
    <FormField inline label={field.label} hint={hint} error={field.validationError}>{control=><FieldInput {...control} type="checkbox" aria-label={field.label} checked={!!field.value} onChange={(event:any)=>update(event.target.checked)}/>}</FormField>
  </div>;
  return (
    <Field data-setting-field={identity} data-invalid={!!field.validationError} orientation={field.type === "checkbox" ? "horizontal" : "vertical"} className={field.type==='json'?'min-w-0 full-field':'min-w-0'}>
      <FieldLabel htmlFor={id}>{field.label}</FieldLabel>
      {field.type === "select" ? (
        <ChoiceSelect
          id={id}
          aria-label={field.label}
          aria-invalid={!!field.validationError}
          aria-describedby={describedBy}
          value={field.value}
          onChange={(e: any) => update(e.target.value)}
        >
          {field.options.map((option: string) => (
            <option key={option} value={option}>
              {option}
            </option>
          ))}
        </ChoiceSelect>
      ) : field.type === "json" ? (
        <Textarea
          id={id}
          aria-label={field.label}
          aria-invalid={!!field.validationError}
          aria-describedby={describedBy}
          value={String(field.value)}
          rows={6}
          className="min-h-36 font-mono text-sm"
          placeholder={field._definition?.type==='workflow'?'{"1":{"class_type":"CLIPTextEncode","inputs":{"text":"{{prompt}}"}}}':'例如 {}；每个分支填写完整工作流节点对象'}
          onChange={(e) => update(e.target.value)}
        />
      ) : (
        <ValueControl
          id={id}
          aria-label={field.label}
          aria-invalid={!!field.validationError}
          aria-describedby={describedBy}
          type={field.type || "text"}
          className={field.type === "checkbox" ? "switch" : undefined}
          value={field.type === "checkbox" ? undefined : field.value}
          checked={!!field.value}
          min={field.min}
          max={field.max}
          step={field._definition?.step || "1"}
          title={field.type==='number'?[field.min!=null?'最小 '+field.min:'',field.max!=null?'最大 '+field.max:''].filter(Boolean).join(' · '):undefined}
          onChange={(e: any) =>
            update(
              field.type === "checkbox"
                ? e.target.checked
                : field.type === "number" && e.target.value !== ""
                  ? Number(e.target.value)
                  : e.target.value)
          }
        />
      )}
      {hint&&<p id={hintId} className="settings-field-hint">{hint}</p>}
      {field.type==='json'&&<p className="text-sm text-muted-foreground">填写 JSON 对象；保存前会校验格式和工作流节点。可选覆盖留空时沿用默认。</p>}
      {field.validationError&&<FieldError id={validationId} data-feedback-kind="error">{field.validationError}</FieldError>}
    </Field>
  );
}

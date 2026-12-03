const clone = (value) => JSON.parse(JSON.stringify(value));
/** Advance only this command's acknowledged versions; retain input typed in flight. */
export function acknowledgeConfiguration(
  { catalog, versions, settings, endpoints, bindings, quiet },
  operation,
  receipt,
) {
  const body = operation.body;
  Object.assign(versions, receipt.applied_versions || {});
  catalog.versions = { ...versions };
  if (operation.operation === "endpoint") {
    const source = {
      ...catalog.endpoints.find((e) => e.id === body.endpointId),
      id: body.endpointId,
      kind: body.kind,
      base_url: body.baseUrl.replace(/\/+$/, ""),
      secret_purpose: body.secretPurpose,
    };
    if (body.clearSecrets?.includes(body.secretPurpose))
      source.secret_configured = false;
    else if (body.secrets?.[body.secretPurpose] && body.secrets[body.secretPurpose] !== 'configured')
      source.secret_configured = true;
    const original = endpoints.find(
      (e) =>
        e.id === operation.formId ||
        e._source?.id === source.id ||
        e.name === source.id,
    );
    if (original) {
      const previousId = original.id;
      original._source = source;
      original.id = source.id;
      for (const binding of bindings)
        if (binding.endpoint === previousId) binding.endpoint = source.id;
    }
    catalog.endpoints = catalog.endpoints
      .filter((e) => e.id !== source.id)
      .concat(source);
    if (operation.connectionChanged !== false) {
      catalog.bindings = catalog.bindings.filter(
        (b) => b.endpoint_id !== source.id,
      );
      for (const binding of bindings)
        if (binding._source?.endpoint_id === source.id)
          binding._source = undefined;
    }
  }
  if (operation.operation === "binding") {
    if (body.clearOverride) {
      const field = bindings.find((b) => b.role === body.role);
      if (field) {
        field._source = undefined;
        const previous = operation.previousDraft;
        if (field.clearOverride && previous && field.endpoint === previous.endpoint && field.model === previous.model && field.timeout === previous.timeout && field.temperature === previous.temperature && field.topP === previous.topP) {
          field.endpoint = "";
          field.model = "";
          field.timeout = "";
          field.temperature = "";
          field.topP = "";
        }
        field.clearOverride = false;
      }
      catalog.bindings = catalog.bindings.filter((b) => b.role !== body.role);
      return;
    }
    const field = bindings.find((b) => b.role === body.role);
    const source = {
      role: body.role,
      endpoint_id: body.endpointId,
      model_id: body.modelId,
      timeout_seconds: body.timeoutSeconds,
      temperature: Object.hasOwn(body, "temperature") ? body.temperature : field?._source?.temperature ?? null,
      top_p: Object.hasOwn(body, "topP") ? body.topP : field?._source?.top_p ?? null,
    };
    if (field) {
      field._source = source;
    }
    catalog.bindings = catalog.bindings
      .filter((b) => b.role !== source.role)
      .concat(source);
  }
  for (const [key, value] of Object.entries(body.values || {})) {
    catalog.effective_values[key] = clone(value);
    if(catalog.value_sources)catalog.value_sources[key]='stored';
    for(const group of settings)if(group.valueSources&&group.fields.some(field=>field._settingKey===key))group.valueSources[key]='stored';
    for (const group of settings)
      for (const field of group.fields)
        if (field._settingKey === key) field._initial = value[field._key];
    if (key === "product.autonomy" && quiet.character === "全部角色")
      quiet._source = clone(value.quiet_hours || {});
  }
  if (
    operation.operation === "autonomy" &&
    quiet._policy?.fluctlight_id === operation.fid
  ) {
    quiet._policy = {
      ...quiet._policy,
      revision: receipt.revision,
      quiet_hours: clone(body.quietHours),
    };
    quiet._source = clone(body.quietHours);
  }
}

/** A secret receipt can clear only its own purpose's unchanged input. */
export function clearAcknowledgedCredentials(endpoints, submitted, body) {
  const purposes = new Set([
    ...Object.keys(body.secrets || {}),
    ...(body.clearSecrets || []),
  ]);
  const purpose = (e) =>
    e._source?.secret_purpose || "provider:" + (e._source?.id || e.name);
  for (const endpoint of endpoints) {
    const key = purpose(endpoint);
    if (!purposes.has(key)) continue;
    const original = submitted.find((e) => purpose(e) === key);
    if (!original) continue;
    if (endpoint.secret === original.secret) endpoint.secret = "";
    if (endpoint.clearSecret === original.clearSecret)
      endpoint.clearSecret = false;
  }
}

/** A settings secret receipt updates only its purpose's configured state and
 * clears the matching input when it is still what was submitted. */
export function acknowledgeSettingSecrets(catalog, settings, submitted, body) {
  const set = Object.entries(body.secrets || {}).filter(([, value]) => typeof value === "string" && value && value !== "configured").map(([purpose]) => purpose),
    cleared = body.clearSecrets || [];
  if (!set.length && !cleared.length) return;
  const configured = new Set(catalog.configured_secrets || []);
  for (const purpose of set) configured.add(purpose);
  for (const purpose of cleared) configured.delete(purpose);
  catalog.configured_secrets = [...configured].sort();
  const original = new Map(submitted.flatMap((group) => group.fields).filter((field) => field.type === "secret").map((field) => [field._secretPurpose, field]));
  for (const group of settings)
    for (const field of group.fields) {
      const purpose = field._secretPurpose;
      if (field.type !== "secret" || (!set.includes(purpose) && !cleared.includes(purpose))) continue;
      field.configured = configured.has(purpose);
      const sent = original.get(purpose);
      if (sent && field.value === sent.value) field.value = "";
      if (sent && !!field.clear === !!sent.clear) field.clear = false;
    }
}

// The error types the service reports a provider failure with (the API's
// enum, docs/REVIEW.md#공급자가-계속-실패할-때); any other value is dropped.
export const providerErrors: readonly string[] = ['APIError', 'ModelNotFoundError', 'ProviderAuthError', 'ProviderModelNotFoundError',
  'provider.auth', 'provider.budget-limit', 'provider.chatgpt-limit', 'provider.chatgpt-workspace-limit', 'provider.content-filter',
  'provider.error', 'provider.free-limit', 'provider.go-limit', 'provider.internal', 'provider.invalid-output', 'provider.invalid-request',
  'provider.model-budget-limit', 'provider.no-route', 'provider.quota', 'provider.rate-limit', 'provider.timeout', 'provider.transport',
  'provider.unknown', 'provider.unsupported-operation', 'other'];

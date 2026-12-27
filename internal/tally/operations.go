package tally

type Operation string

const (
	ListForms              Operation = "list_forms"
	CreateForm             Operation = "create_form"
	GetForm                Operation = "get_form"
	UpdateForm             Operation = "update_form"
	DeleteForm             Operation = "delete_form"
	GetMe                  Operation = "get_me"
	ListWorkspaces         Operation = "list_workspaces"
	CreateWorkspace        Operation = "create_workspace"
	GetWorkspace           Operation = "get_workspace"
	UpdateWorkspace        Operation = "update_workspace"
	DeleteWorkspace        Operation = "delete_workspace"
	ListFolders            Operation = "list_folders"
	CreateFolder           Operation = "create_folder"
	UpdateFolder           Operation = "update_folder"
	DeleteFolder           Operation = "delete_folder"
	ListOrganizationUsers  Operation = "list_organization_users"
	DeleteOrganizationUser Operation = "delete_organization_user"
	ListInvites            Operation = "list_invites"
	CreateInvite           Operation = "create_invite"
	DeleteInvite           Operation = "delete_invite"
	ListQuestions          Operation = "list_questions"
	UpdateQuestion         Operation = "update_question"
	GetBlocks              Operation = "get_blocks"
	UpdateBlocks           Operation = "update_blocks"
	ListSubmissions        Operation = "list_submissions"
	GetSubmission          Operation = "get_submission"
	DeleteSubmission       Operation = "delete_submission"
	GetMetrics             Operation = "get_metrics"
	GetVisits              Operation = "get_visits"
	GetSubmissionAnalytics Operation = "get_submission_analytics"
	GetDimensions          Operation = "get_dimensions"
	GetDropOff             Operation = "get_drop_off"
	ListWebhooks           Operation = "list_webhooks"
	CreateWebhook          Operation = "create_webhook"
	UpdateWebhook          Operation = "update_webhook"
	DeleteWebhook          Operation = "delete_webhook"
	ListWebhookEvents      Operation = "list_webhook_events"
	RetryWebhookEvent      Operation = "retry_webhook_event"
)

type operation struct {
	method, path string
	excluded     bool
}

var operations = map[Operation]operation{
	ListForms: {"GET", "/forms", false}, CreateForm: {"POST", "/forms", false},
	GetForm: {"GET", "/forms/{formId}", false}, UpdateForm: {"PATCH", "/forms/{formId}", false}, DeleteForm: {"DELETE", "/forms/{formId}", false},
	GetMe:          {"GET", "/users/me", false},
	ListWorkspaces: {"GET", "/workspaces", false}, CreateWorkspace: {"POST", "/workspaces", false},
	GetWorkspace: {"GET", "/workspaces/{workspaceId}", false}, UpdateWorkspace: {"PATCH", "/workspaces/{workspaceId}", false}, DeleteWorkspace: {"DELETE", "/workspaces/{workspaceId}", false},
	ListFolders: {"GET", "/workspaces/{workspaceId}/folders", false}, CreateFolder: {"POST", "/workspaces/{workspaceId}/folders", false}, UpdateFolder: {"PATCH", "/workspaces/{workspaceId}/folders/{id}", false}, DeleteFolder: {"DELETE", "/workspaces/{workspaceId}/folders/{id}", false},
	ListOrganizationUsers: {"GET", "/organizations/{organizationId}/users", false}, DeleteOrganizationUser: {"DELETE", "/organizations/{organizationId}/users/{userId}", true},
	ListInvites: {"GET", "/organizations/{organizationId}/invites", false}, CreateInvite: {"POST", "/organizations/{organizationId}/invites", false}, DeleteInvite: {"DELETE", "/organizations/{organizationId}/invites/{inviteId}", false},
	ListQuestions: {"GET", "/forms/{formId}/questions", false}, UpdateQuestion: {"PATCH", "/forms/{formId}/questions/{questionId}", false},
	GetBlocks: {"GET", "/forms/{formId}/blocks", false}, UpdateBlocks: {"PATCH", "/forms/{formId}/blocks", false},
	ListSubmissions: {"GET", "/forms/{formId}/submissions", false}, GetSubmission: {"GET", "/forms/{formId}/submissions/{submissionId}", false}, DeleteSubmission: {"DELETE", "/forms/{formId}/submissions/{submissionId}", true},
	GetMetrics: {"GET", "/forms/{formId}/analytics/metrics", false}, GetVisits: {"GET", "/forms/{formId}/analytics/visits", false}, GetSubmissionAnalytics: {"GET", "/forms/{formId}/analytics/submissions", false}, GetDimensions: {"GET", "/forms/{formId}/analytics/dimensions", false}, GetDropOff: {"GET", "/forms/{formId}/analytics/drop-off", false},
	ListWebhooks: {"GET", "/webhooks", false}, CreateWebhook: {"POST", "/webhooks", false}, UpdateWebhook: {"PATCH", "/webhooks/{webhookId}", false}, DeleteWebhook: {"DELETE", "/webhooks/{webhookId}", false}, ListWebhookEvents: {"GET", "/webhooks/{webhookId}/events", false}, RetryWebhookEvent: {"POST", "/webhooks/{webhookId}/events/{eventId}", true},
}

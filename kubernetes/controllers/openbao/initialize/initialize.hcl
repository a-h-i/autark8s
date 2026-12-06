# What OpenBao sets up on its first start, as the root token it then revokes. It runs once: later
# changes are made by an admin signed in through OIDC.

initialize "audit" {
  request "stdout" {
    operation = "update"
    path = "sys/audit/stdout"
    data = {
      type = "file"
      options = {
        file_path = "stdout"
      }
    }
  }
}

initialize "secrets" {
  request "kv" {
    operation = "update"
    path = "sys/mounts/secret"
    data = {
      type = "kv"
      options = {
        version = "2"
      }
    }
  }
}

initialize "kubernetes" {
  request "enable" {
    operation = "update"
    path = "sys/auth/kubernetes"
    data = {
      type = "kubernetes"
    }
  }

  # OpenBao reviews tokens with its own service account, from inside the cluster.
  request "config" {
    operation = "update"
    path = "auth/kubernetes/config"
    data = {
      kubernetes_host = "https://kubernetes.default.svc"
    }
  }

  # Its accessor names the mount in the namespace-store policy's template.
  request "read-mount" {
    operation = "read"
    path = "sys/auth/kubernetes"
  }
}

initialize "policies" {
  # A caller reaches only secret/<its own namespace>/.
  request "namespace-store" {
    operation = "update"
    path = "sys/policies/acl/namespace-store"
    data = {
      policy = {
        eval_type = "string"
        eval_source = "cel"
        expression = <<-EOT
          'path "secret/data/{{identity.entity.aliases.' + responses['kubernetes']['read-mount']['data']['accessor'] + '.metadata.service_account_namespace}}/*" {\n  capabilities = ["create", "read", "update", "patch", "delete"]\n}\n' +
          'path "secret/metadata/{{identity.entity.aliases.' + responses['kubernetes']['read-mount']['data']['accessor'] + '.metadata.service_account_namespace}}/*" {\n  capabilities = ["create", "read", "update", "patch", "delete", "list"]\n}\n'
        EOT
      }
    }
  }

  request "snapshot" {
    operation = "update"
    path = "sys/policies/acl/snapshot"
    data = {
      policy = <<-EOT
        path "sys/storage/raft/snapshot" {
          capabilities = ["read"]
        }
      EOT
    }
  }

  request "admin" {
    operation = "update"
    path = "sys/policies/acl/admin"
    data = {
      policy = <<-EOT
        path "*" {
          capabilities = ["create", "read", "update", "patch", "delete", "list", "sudo"]
        }
      EOT
    }
  }
}

initialize "roles" {
  # The service account openbao-store of any namespace, with a token issued for the audience openbao.
  request "namespace-store" {
    operation = "update"
    path = "auth/kubernetes/role/namespace-store"
    data = {
      bound_service_account_names = ["openbao-store"]
      bound_service_account_namespaces = ["*"]
      audience = "openbao"
      token_policies = ["namespace-store"]
      token_ttl = "1h"
    }
  }

  request "snapshot" {
    operation = "update"
    path = "auth/kubernetes/role/snapshot"
    data = {
      bound_service_account_names = ["openbao-snapshot"]
      bound_service_account_namespaces = ["openbao"]
      token_policies = ["snapshot"]
      token_ttl = "10m"
    }
  }
}

initialize "oidc" {
  request "enable" {
    operation = "update"
    path = "sys/auth/oidc"
    data = {
      type = "oidc"
    }
  }

  request "config" {
    operation = "update"
    path = "auth/oidc/config"
    data = {
      oidc_discovery_url = "${OIDC_ISSUER_URL}"
      oidc_client_id = "${OPENBAO_OIDC_CLIENT_ID}"
      oidc_client_secret = {
        eval_type = "string"
        eval_source = "env"
        env_var = "OPENBAO_OIDC_CLIENT_SECRET"
        require_present = true
      }
      default_role = "admin"
    }
  }

  # The operators' admin group; the callbacks are the CLI's and the UI's through a port-forward.
  request "admin" {
    operation = "update"
    path = "auth/oidc/role/admin"
    data = {
      role_type = "oidc"
      user_claim = "${OIDC_USERNAME_CLAIM}"
      groups_claim = "${OIDC_GROUPS_CLAIM}"
      bound_claims = {
        "${OIDC_GROUPS_CLAIM}" = ["admin"]
      }
      oidc_scopes = ["openid", "profile"]
      allowed_redirect_uris = [
        "http://localhost:8250/oidc/callback",
        "http://localhost:8200/ui/vault/auth/oidc/oidc/callback",
      ]
      token_policies = ["admin"]
      token_ttl = "1h"
    }
  }
}

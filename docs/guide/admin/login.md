# Login methods

KubeBound supports three ways to log in, side by side: **local** accounts, **LDAP / Active Directory** and **OIDC**
(Keycloak, Entra ID, Authentik and other OpenID Connect providers). LDAP and OIDC are set under
*System → Settings → Login*, or with environment variables.

![The login page](../../images/login.png)

## Where settings come from

Each LDAP and OIDC field can come from the **environment** or from the **database** (the Login tab):

- A field set by a `OIDC_*` or `LDAP_*` variable wins and cannot be changed in the UI.
- OIDC and LDAP users need an e-mail address in the provider or directory; without one the login is refused with
  that reason.
- Every other field uses the value saved in the Login tab. Mixing works — for example the issuer and client secret
  in the environment, the groups claim in the UI.
- **Save and apply** takes effect at once, without a restart. If a needed value is missing or the new OIDC settings
  cannot reach the provider, saving is refused with the reason and the current login keeps working.
- **Test OIDC** and **Test LDAP** check the provider (OIDC discovery) or the directory (connect and bind with the
  search account) without saving.
- Secrets (client secret, bind password) are stored encrypted and never shown again; **Remove client** and **Remove
  bind password** delete them.

## OIDC

| Field | Example | Meaning |
|---|---|---|
| Issuer URL | `https://keycloak.example.com/realms/main` | the provider; OIDC is on when this is set |
| Client ID, Client secret | `kubebound` | a confidential client at the provider |
| Scopes | `openid profile email` | add one only if your provider needs it for groups |
| Groups claim | `groups` | where groups are in the ID token (below) |
| Username claim | `preferred_username` | which claim becomes the username |
| Only accept e-mail addresses the provider has verified | on | turn off only if your provider does not verify e-mails |
| Log out at the provider too | on | **Log out** also ends the provider login, so the next login asks for the password; with single sign-on this ends the user's other apps' sessions too |

At the provider, set the redirect URI to `<BASE_URL>/api/v1/auth/oidc/callback` and, for logout, the
post-logout redirect URI to `<BASE_URL>/login` (Keycloak: *Valid post logout redirect URIs*). A provider
without a logout endpoint, or one that cannot be reached, ends only the KubeBound session.

### Groups claim

A **dot path** into the ID token; the value may be a list or a single string:

| Path | Typical source |
|---|---|
| `groups` | Keycloak *Group Membership* mapper (turn *Full group path* off for plain names) |
| `realm_access.roles` | Keycloak realm roles |
| `resource_access.kubebound.roles` | Keycloak client roles of client `kubebound` |

Groups become `oidc:<name>`, exactly as sent — `oidc:Platform Team` keeps its space.

## LDAP / Active Directory

| Field | Example |
|---|---|
| URL | `ldaps://dc.example.com:636` or `ldap+starttls://dc.example.com:389` |
| Bind DN (search account), Bind password | `CN=svc-kubebound,OU=Service,DC=example,DC=com` |
| User base, User filter | `OU=Users,DC=example,DC=com`, `(sAMAccountName=%s)` — `%s` is the username; AD logins by short name or `user@domain`: `(\|(sAMAccountName=%s)(userPrincipalName=%s))` |
| Group base, Group filter | empty = use the user's `memberOf`; or a base and `(member=%s)` — `%s` is the user's DN |

For nested AD groups use the filter `(member:1.2.840.113556.1.4.1941:=%s)` with a group base. Groups become
`ldap:<name>` (the group's CN). An internal CA goes into `EXTRA_CA_DIR` or `LDAP_CA_FILE` — the CA file is
environment-only.

### Insecure LDAP

`ldap://` (no TLS) and **Do not verify the server certificate** both work, but:

> **Warning.** `ldap://` sends every login password and the search account's password over the network in clear
> text. Skipping certificate checks still encrypts, but anyone who can intercept the connection can read the same
> passwords. Use them only for a short test or on a network you fully trust. While either is on, KubeBound logs a
> `WARN` line starting with `INSECURE LDAP:` at every start and on save, and the Login tab shows a warning. The safe
> fix is a certificate on the directory (StartTLS works on port 389) with its CA in `EXTRA_CA_DIR`.

## Local accounts

Created under *Users & roles → New local user*, plus the bootstrap admin. With `LOCAL_LOGIN=admin-only`
only admins can log in with a local account — the way in when LDAP or OIDC is down; other local accounts are refused.

## Login protection

Failed logins are limited: by default 5 per user and address and 20 per address within 15 minutes
(`LOGIN_LIMIT_PER_USER`, `LOGIN_LIMIT_PER_IP`). Behind a proxy, set
`USE_FORWARDED_HEADERS=true` and `TRUSTED_PROXIES` so the limit counts real client addresses.
Sessions end when a user is disabled, changes password, or logs out.

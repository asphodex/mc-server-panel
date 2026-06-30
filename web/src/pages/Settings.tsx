import { useState } from "react";
import { api } from "../api";
import { useApp } from "../store";
import { Spinner } from "../lib";

export default function Settings() {
  const { user, logout, pushToast } = useApp();
  const [username, setUsername] = useState(user || "");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);

  async function save() {
    if (password && password !== confirm) {
      pushToast({ level: "error", title: "Passwords do not match" });
      return;
    }
    setBusy(true);
    try {
      await api.changeAccount(username !== user ? username : "", password);
      pushToast({ level: "success", title: "Account updated", msg: "Sign in again with the new credentials" });
      if (password || username !== user) setTimeout(logout, 1200);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Update failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Settings</div>
          <div className="page-sub">Manage the administrator account</div>
        </div>
      </div>

      <div className="grid" style={{ gridTemplateColumns: "minmax(0, 480px)" }}>
        <div className="glass card">
          <div style={{ fontWeight: 650, marginBottom: 6 }}>Administrator credentials</div>
          <div className="muted" style={{ marginBottom: 18 }}>
            The bootstrap admin comes from the panel's <span className="kbd">.env</span>. Changes here override it and are
            stored securely (hashed) in the database.
          </div>
          <div className="field">
            <label>Username</label>
            <input value={username} onChange={(e) => setUsername(e.target.value)} />
          </div>
          <div className="field">
            <label>New password (leave blank to keep current)</label>
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <div className="field">
            <label>Confirm new password</label>
            <input type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </div>
          <button className="btn btn-primary" onClick={save} disabled={busy}>
            {busy ? <Spinner /> : "Update Account"}
          </button>
        </div>
      </div>
    </div>
  );
}

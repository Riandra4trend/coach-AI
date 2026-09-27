"use client";

import { useState } from "react";
import { api, orgPath, useAction, useResource } from "../../lib/api";
import type { Items, Player } from "../../lib/types";
import { useWorkspace } from "../../components/session";
import { RequireTeam } from "../../components/shell";
import { Badge, DataForm, Empty, ErrorNotice, Loading, Modal, PageHeading, type Field, type FormValues } from "../../components/ui";

const statuses = ["AVAILABLE", "INJURED", "UNAVAILABLE", "REHABILITATION", "INACTIVE"];

const fields: Field[] = [
  { name: "first_name", label: "First name", required: true },
  { name: "last_name", label: "Last name" },
  { name: "date_of_birth", label: "Date of birth", type: "date", hint: "Used to keep sessions age appropriate" },
  { name: "position", label: "Position", hint: "For example: MIDFIELDER" },
  {
    name: "dominant_foot", label: "Dominant foot", type: "select",
    options: [{ value: "RIGHT", label: "Right" }, { value: "LEFT", label: "Left" }, { value: "BOTH", label: "Both" }],
  },
  { name: "shirt_number", label: "Shirt number", type: "number", min: 0, max: 999 },
  {
    name: "status", label: "Availability", type: "select",
    options: statuses.map((status) => ({ value: status, label: status.charAt(0) + status.slice(1).toLowerCase() })),
  },
  { name: "notes", label: "Notes", type: "textarea", hint: "Current development area rather than a permanent label" },
];

function toPayload(values: FormValues) {
  return {
    first_name: values.first_name,
    last_name: values.last_name,
    date_of_birth: values.date_of_birth,
    position: values.position,
    dominant_foot: values.dominant_foot || "RIGHT",
    shirt_number: values.shirt_number === "" || values.shirt_number === undefined ? null : Number(values.shirt_number),
    status: values.status || "AVAILABLE",
    notes: values.notes,
  };
}

function statusTone(status: string) {
  if (status === "AVAILABLE") return "green";
  if (status === "INJURED") return "red";
  if (status === "REHABILITATION") return "amber";
  return "";
}

export default function PlayersPage() {
  const { organizationId, teamId, team } = useWorkspace();
  const players = useResource<Items<Player>>(organizationId && teamId ? orgPath(organizationId, `/teams/${teamId}/players`) : null);
  const [creating, setCreating] = useState(false);
  const [editing, setEditing] = useState<Player | null>(null);

  const save = useAction(async (input: { id?: string; values: FormValues }) =>
    api<Player>(
      input.id ? orgPath(organizationId, `/players/${input.id}`) : orgPath(organizationId, `/teams/${teamId}/players`),
      { method: input.id ? "PATCH" : "POST", body: toPayload(input.values) },
    ));

  return (
    <>
      <PageHeading
        title={team ? `${team.name} squad` : "Players"}
        description="Availability drives session planning: the AI coach reads the squad before recommending player counts."
        actions={<button className="button" type="button" onClick={() => setCreating(true)} disabled={!teamId}>Add player</button>}
      />
      <RequireTeam>
        {players.isLoading && <Loading label="Loading squad…" />}
        <ErrorNotice error={players.error} />
        {players.data && (players.data.items.length === 0 ? (
          <Empty title="No players in this team"><p>Add players so sessions, attendance and availability reflect your real squad.</p></Empty>
        ) : (
          <div className="table-wrap">
            <table>
              <thead><tr><th>#</th><th>Player</th><th>Position</th><th>Foot</th><th>Availability</th><th></th></tr></thead>
              <tbody>
                {players.data.items.map((player) => (
                  <tr key={player.id}>
                    <td className="small">{player.shirt_number ?? <span className="muted">Not set</span>}</td>
                    <td>
                      <strong>{player.first_name} {player.last_name}</strong>
                      {player.notes && <div className="muted small">{player.notes}</div>}
                    </td>
                    <td className="small">{player.position || <span className="muted">Not set</span>}</td>
                    <td className="small">{player.dominant_foot}</td>
                    <td><span className={`badge ${statusTone(player.status)}`}>{player.status}</span></td>
                    <td><button className="button secondary small" type="button" onClick={() => setEditing(player)}>Edit</button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
      </RequireTeam>

      <Modal title="Add player" description={`New player in ${team?.name ?? "the active team"}.`} open={creating} onOpenChange={setCreating}>
        <DataForm
          fields={fields}
          submitLabel="Add player"
          error={save.error}
          pending={save.isPending}
          initial={{ dominant_foot: "RIGHT", status: "AVAILABLE" }}
          onSubmit={async (values) => { await save.mutateAsync({ values }); setCreating(false); }}
        />
      </Modal>

      <Modal
        title={editing ? `Edit ${editing.first_name} ${editing.last_name}` : "Edit player"}
        description="Record the current development area rather than a permanent label."
        open={!!editing}
        onOpenChange={(open) => !open && setEditing(null)}
      >
        {editing && (
          <DataForm
            fields={fields}
            submitLabel="Save player"
            error={save.error}
            pending={save.isPending}
            initial={{
              first_name: editing.first_name, last_name: editing.last_name, date_of_birth: editing.date_of_birth ?? "",
              position: editing.position, dominant_foot: editing.dominant_foot,
              shirt_number: editing.shirt_number === null ? "" : String(editing.shirt_number),
              status: editing.status, notes: editing.notes,
            }}
            onSubmit={async (values) => { await save.mutateAsync({ id: editing.id, values }); setEditing(null); }}
          />
        )}
      </Modal>
    </>
  );
}

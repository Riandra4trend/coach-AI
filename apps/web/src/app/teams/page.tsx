"use client";

import { useState } from "react";
import { api, lines, orgPath, useAction, useResource } from "../../lib/api";
import type { Items, Team } from "../../lib/types";
import { useWorkspace } from "../../components/session";
import { Badge, DataForm, Empty, ErrorNotice, Loading, Modal, PageHeading, type Field, type FormValues } from "../../components/ui";

const fields: Field[] = [
  { name: "name", label: "Team name", required: true, hint: "For example: U14 Garuda" },
  { name: "age_group", label: "Age group", required: true, hint: "U8, U10, U12, U14, U16 or Senior" },
  { name: "level", label: "Level", hint: "Academy, development, competitive" },
  { name: "season", label: "Season", hint: "For example: 2026/2027" },
  { name: "formation", label: "Preferred formation", hint: "For example: 1-4-3-3" },
  { name: "duration_minutes", label: "Typical session length (minutes)", type: "number", min: 20, max: 300 },
  {
    name: "training_days", label: "Training days", type: "textarea",
    hint: "One weekday per line: MONDAY, TUESDAY, WEDNESDAY, THURSDAY, FRIDAY, SATURDAY, SUNDAY",
  },
  {
    name: "philosophy", label: "Playing philosophy", type: "textarea",
    hint: "How this team plays. The AI coach uses this when drafting sessions.",
  },
];

function toPayload(values: FormValues) {
  return {
    name: values.name,
    age_group: values.age_group,
    level: values.level,
    season: values.season,
    formation: values.formation,
    philosophy: values.philosophy,
    academy_id: "",
    training_days: lines(values.training_days || "").map((day) => day.toUpperCase()),
    duration_minutes: Number(values.duration_minutes || 75),
  };
}

export default function TeamsPage() {
  const { organizationId, selectTeam, refresh } = useWorkspace();
  const teams = useResource<Items<Team>>(organizationId ? orgPath(organizationId, "/teams") : null);
  const [editing, setEditing] = useState<Team | null>(null);
  const [creating, setCreating] = useState(false);

  const save = useAction(async (input: { id?: string; values: FormValues }) => {
    const path = input.id ? orgPath(organizationId, `/teams/${input.id}`) : orgPath(organizationId, "/teams");
    return api<Team>(path, { method: input.id ? "PATCH" : "POST", body: toPayload(input.values) });
  });

  return (
    <>
      <PageHeading
        title="Teams"
        description="Every team belongs to this organization only. Coaches see the teams they are assigned to; owners and directors see all of them."
        actions={<button className="button" type="button" onClick={() => setCreating(true)}>Add team</button>}
      />
      {teams.isLoading && <Loading label="Loading teams…" />}
      <ErrorNotice error={teams.error} />
      {teams.data && (teams.data.items.length === 0 ? (
        <Empty title="No teams yet"><p>Add your first team to start planning training and building a schedule.</p></Empty>
      ) : (
        <div className="table-wrap">
          <table>
            <thead><tr><th>Team</th><th>Age group</th><th>Training days</th><th>Session</th><th>Formation</th><th></th></tr></thead>
            <tbody>
              {teams.data.items.map((team) => (
                <tr key={team.id}>
                  <td><strong>{team.name}</strong>{team.season && <div className="muted small">{team.season}</div>}</td>
                  <td><Badge>{team.age_group}</Badge></td>
                  <td className="small">{team.training_days.length ? team.training_days.join(", ") : <span className="muted">Not set</span>}</td>
                  <td className="small">{team.duration_minutes} min</td>
                  <td className="small">{team.formation || <span className="muted">Not set</span>}</td>
                  <td>
                    <div className="actions">
                      <button className="button secondary small" type="button" onClick={() => { selectTeam(team.id); }}>Make active</button>
                      <button className="button secondary small" type="button" onClick={() => setEditing(team)}>Edit</button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ))}

      <Modal
        title="Add team"
        description="Create a team in this organization. You are assigned to it automatically."
        open={creating}
        onOpenChange={setCreating}
      >
        <DataForm
          fields={fields}
          submitLabel="Create team"
          error={save.error}
          pending={save.isPending}
          initial={{ duration_minutes: "75" }}
          onSubmit={async (values) => {
            const created = await save.mutateAsync({ values });
            selectTeam(created.id);
            refresh();
            setCreating(false);
          }}
        />
      </Modal>

      <Modal
        title={`Edit ${editing?.name ?? "team"}`}
        description="Changes apply to this team's profile, which the AI coach reads when drafting sessions."
        open={!!editing}
        onOpenChange={(open) => !open && setEditing(null)}
      >
        {editing && (
          <DataForm
            fields={fields}
            submitLabel="Save team"
            error={save.error}
            pending={save.isPending}
            initial={{
              name: editing.name, age_group: editing.age_group, level: editing.level, season: editing.season,
              formation: editing.formation, philosophy: editing.philosophy,
              duration_minutes: String(editing.duration_minutes), training_days: editing.training_days.join("\n"),
            }}
            onSubmit={async (values) => {
              await save.mutateAsync({ id: editing.id, values });
              setEditing(null);
            }}
          />
        )}
      </Modal>
    </>
  );
}

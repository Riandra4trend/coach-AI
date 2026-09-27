"use client";

import { useState } from "react";
import { api, orgPath, useAction, useResource } from "../../lib/api";
import type { Facility, Inventory, Items } from "../../lib/types";
import { useSession, useWorkspace } from "../../components/session";
import { Badge, Confirm, DataForm, Empty, ErrorNotice, Loading, Modal, PageHeading, type Field, type FormValues } from "../../components/ui";

type Membership = { user_id: string; email: string; name: string; role: string; permissions: string[]; team_ids: string[] };

const roles = [
  "OWNER", "ACADEMY_ADMIN", "TECHNICAL_DIRECTOR", "HEAD_COACH", "ASSISTANT_COACH",
  "ANALYST", "STRENGTH_COACH", "TEAM_MANAGER", "PLAYER", "PARENT",
];

export default function SettingsPage() {
  const { organizationId, organization, teams } = useWorkspace();
  const { identity, capabilities } = useSession();
  const [invite, setInvite] = useState(false);
  const [addFacility, setAddFacility] = useState(false);
  const [addEquipment, setAddEquipment] = useState(false);
  const [actionError, setActionError] = useState<unknown>(null);

  const members = useResource<Items<Membership>>(organizationId ? orgPath(organizationId, "/memberships") : null);
  const facilities = useResource<Items<Facility>>(organizationId ? orgPath(organizationId, "/facilities") : null);
  const equipment = useResource<Items<Inventory>>(organizationId ? orgPath(organizationId, "/equipment") : null);

  const saveMember = useAction(async (input: { id?: string; values: FormValues }) => {
    const body = {
      email: input.values.email,
      role: input.values.role,
      permissions: [],
      team_ids: input.values.team_ids ? input.values.team_ids.split(",").filter(Boolean) : [],
    };
    return api(input.id ? orgPath(organizationId, `/memberships/${input.id}`) : orgPath(organizationId, "/memberships"),
      { method: input.id ? "PATCH" : "POST", body });
  });
  const removeMember = useAction(async (id: string) => api(orgPath(organizationId, `/memberships/${id}`), { method: "DELETE" }));
  const createFacility = useAction(async (values: FormValues) =>
    api(orgPath(organizationId, "/facilities"), {
      method: "POST", body: { name: values.name, location: values.location || "", capacity: Number(values.capacity || 1) },
    }));
  const createEquipment = useAction(async (values: FormValues) =>
    api(orgPath(organizationId, "/equipment"), {
      method: "POST",
      body: { name: values.name, quantity: Number(values.quantity || 0), condition: values.condition || "GOOD", location: values.location || "" },
    }));

  const memberFields: Field[] = [
    { name: "email", label: "Email of an existing account", type: "email", required: true, hint: "They must have signed in at least once." },
    { name: "role", label: "Role", type: "select", required: true, options: roles.map((role) => ({ value: role, label: role.replace(/_/g, " ") })) },
    {
      name: "team_ids", label: "Team assignments", type: "select",
      options: teams.map((team) => ({ value: team.id, label: team.name })),
      hint: "Coaches only reach the teams they are assigned to. Owners and directors reach every team.",
    },
  ];

  return (
    <>
      <PageHeading title="Settings" description="Organization, people and the resources training plans are checked against." />
      <ErrorNotice error={actionError} />

      <section className="grid two">
        <div className="card">
          <h2>Organization</h2>
          <p className="muted small">Signed in as {identity?.user.name} ({identity?.user.email}).</p>
          <div className="stack" style={{ marginTop: 10 }}>
            <div className="between"><span>Name</span><strong>{organization?.name}</strong></div>
            <div className="between"><span>Time zone</span><strong>{organization?.timezone}</strong></div>
            <div className="between"><span>Your role</span><Badge>{organization?.role}</Badge></div>
          </div>
        </div>
        <div className="card">
          <h2>Server capabilities</h2>
          <p className="muted small">What this deployment can actually do right now.</p>
          <div className="stack" style={{ marginTop: 10 }}>
            <div className="between"><span>Google sign-in</span><Badge>{capabilities.google_login ? "Configured" : "Not configured"}</Badge></div>
            <div className="between"><span>Gemini assistant</span><Badge>{capabilities.gemini ? "Configured" : "Not configured"}</Badge></div>
            <div className="between"><span>Google Calendar export</span><Badge>{capabilities.calendar ? "Configured" : "Not configured"}</Badge></div>
            <div className="between"><span>Development sign-in</span><Badge>{capabilities.dev_auth ? "Enabled" : "Disabled"}</Badge></div>
          </div>
        </div>
      </section>

      <section>
        <div className="between"><h2>People</h2><button className="button" type="button" onClick={() => setInvite(true)}>Add member</button></div>
        {members.isLoading && <Loading label="Loading members…" />}
        <ErrorNotice error={members.error} />
        {members.data && (members.data.items.length === 0 ? (
          <Empty title="No members yet"><p>Add coaches once they have signed in for the first time.</p></Empty>
        ) : (
          <div className="table-wrap" style={{ marginTop: 10 }}>
            <table>
              <thead><tr><th>Name</th><th>Email</th><th>Role</th><th>Teams</th><th></th></tr></thead>
              <tbody>
                {members.data.items.map((member) => (
                  <tr key={member.user_id}>
                    <td><strong>{member.name}</strong></td>
                    <td className="small">{member.email}</td>
                    <td><Badge>{member.role.replace(/_/g, " ")}</Badge></td>
                    <td className="small">
                      {member.team_ids.length
                        ? member.team_ids.map((id) => teams.find((team) => team.id === id)?.name ?? "Other team").join(", ")
                        : <span className="muted">All teams by role</span>}
                    </td>
                    <td>
                      {member.user_id !== identity?.user.id && (
                        <Confirm
                          label="Remove"
                          title={`Remove ${member.name}?`}
                          onConfirm={async () => {
                            setActionError(null);
                            try { await removeMember.mutateAsync(member.user_id); } catch (failure) { setActionError(failure); }
                          }}
                        >
                          They lose access to this organization immediately. Their account and any records they created stay intact.
                        </Confirm>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ))}
      </section>

      <section className="grid two">
        <div className="card">
          <div className="between"><h2>Facilities</h2><button className="button secondary small" type="button" onClick={() => setAddFacility(true)}>Add</button></div>
          <p className="muted small">Booking the same facility twice at once is rejected by the calendar.</p>
          {facilities.data && (facilities.data.items.length === 0
            ? <p className="muted small" style={{ marginTop: 8 }}>No facilities recorded.</p>
            : <ul style={{ margin: "8px 0 0", paddingLeft: 18 }}>
              {facilities.data.items.map((facility) => (
                <li key={facility.id} className="small">{facility.name}{facility.location && ` · ${facility.location}`} · {facility.capacity} concurrent</li>
              ))}
            </ul>)}
        </div>
        <div className="card">
          <div className="between"><h2>Equipment</h2><button className="button secondary small" type="button" onClick={() => setAddEquipment(true)}>Add</button></div>
          <p className="muted small">Session plans are checked against these quantities before scheduling.</p>
          {equipment.data && (equipment.data.items.length === 0
            ? <p className="muted small" style={{ marginTop: 8 }}>No equipment recorded.</p>
            : <ul style={{ margin: "8px 0 0", paddingLeft: 18 }}>
              {equipment.data.items.map((item) => (
                <li key={item.id} className="small">{item.quantity} × {item.name} · {item.condition.toLowerCase()}</li>
              ))}
            </ul>)}
        </div>
      </section>

      <Modal title="Add member" description="Give an existing account access to this organization." open={invite} onOpenChange={setInvite}>
        <DataForm
          fields={memberFields}
          submitLabel="Add member"
          pending={saveMember.isPending}
          error={saveMember.error}
          initial={{ role: "ASSISTANT_COACH" }}
          onSubmit={async (values) => { await saveMember.mutateAsync({ values }); setInvite(false); }}
        />
      </Modal>

      <Modal title="Add facility" description="Pitches and indoor spaces the academy can book." open={addFacility} onOpenChange={setAddFacility}>
        <DataForm
          fields={[
            { name: "name", label: "Facility name", required: true },
            { name: "location", label: "Location" },
            { name: "capacity", label: "Concurrent sessions", type: "number", min: 1, max: 100 },
          ]}
          submitLabel="Add facility"
          pending={createFacility.isPending}
          error={createFacility.error}
          initial={{ capacity: "1" }}
          onSubmit={async (values) => { await createFacility.mutateAsync(values); setAddFacility(false); }}
        />
      </Modal>

      <Modal title="Add equipment" description="What the academy owns, so plans stay realistic." open={addEquipment} onOpenChange={setAddEquipment}>
        <DataForm
          fields={[
            { name: "name", label: "Item", required: true, hint: "For example: cone, bib, mini goal" },
            { name: "quantity", label: "Quantity", type: "number", required: true, min: 0, max: 100000 },
            {
              name: "condition", label: "Condition", type: "select",
              options: [{ value: "GOOD", label: "Good" }, { value: "FAIR", label: "Fair" }, { value: "BROKEN", label: "Broken" }],
            },
            { name: "location", label: "Stored at" },
          ]}
          submitLabel="Add equipment"
          pending={createEquipment.isPending}
          error={createEquipment.error}
          initial={{ condition: "GOOD" }}
          onSubmit={async (values) => { await createEquipment.mutateAsync(values); setAddEquipment(false); }}
        />
      </Modal>
    </>
  );
}

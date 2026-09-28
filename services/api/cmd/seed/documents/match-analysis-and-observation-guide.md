# Match Analysis and Coach Observation Guide

Source: Garuda Academy internal coaching document (sample data)

This document is sample data for local testing. It describes a fictional academy and is not an official federation publication.

## Purpose and the most important rule

Match records at Garuda Academy feed the team analytics pages and the AI match review, which cites the numbers when it drafts feedback and training ideas. The review can only be as good as the data. The most important rule in this guide: record missing data as missing, not as zero. Leave a field empty when nobody counted it. A zero means "we counted and there were none", and trend charts and the AI review will treat it exactly that way.

## Before the match

- Decide who records what: one staff member tags events live, another watches the team's focus theme, and a third films the match if possible.
- Choose two or three focus questions linked to the current training objective, for example "Do we find the free player when the goalkeeper starts the build-up?"
- Agree which statistics and event types will be recorded completely, and write this in the match notes afterwards.

## Team statistics and definitions

### Core team statistics

Use the same definitions every match so numbers can be compared over time:
- Possession: the percentage of ball-in-play time our team had the ball, measured with a timing tool or from video. If it was only estimated by eye, say so in the notes or leave it empty.
- Shots: attempts intended to score, including blocked shots and shots off target.
- Shots on target: goals plus shots the goalkeeper saves or a defender stops on the goal line.
- xG (expected goals), where known: the estimated chance that each shot becomes a goal, based on its position and type, added up for the match. Enter xG only from a consistent model or provider, never as a guess.
- Passes and passes completed: attempted passes and those that reached a teammate. Completion is passes completed divided by passes, as a percentage.
- Progressive passes: at Garuda, a completed pass that moves the ball at least 10 metres closer to the opponent's goal, or any completed pass into the opponent's penalty area.
- Final-third entries: the times we move the ball under control into the opponent's third (the ATT zones) by pass or dribble, counted once per possession.
- Turnovers: the times we lose the ball in open play through a misplaced pass, a failed dribble, a poor touch or being tackled. Shots and deliberate clearances are not turnovers.
- Recoveries: the times we win the ball and start our own possession, through an interception, a tackle or collecting a loose ball.
- Duels won: one-against-one contests for the ball, on the ground or in the air, that our player wins.

### Pressing numbers for the U16

For the U16 group, staff may also count pressing numbers from video:
- PPDA (passes allowed per defensive action): the opponent's passes in the part of the pitch where we press (our MID and ATT zones) divided by our tackles, interceptions, challenges and fouls in the same area. A lower number means more intense pressing. Providers define the area differently, so compare only numbers measured the same way.
- High regains: the times we win the ball in the opponent's third (the ATT zones).
- Counter-press regains: the times we win the ball back within about five seconds of losing it.

## Player sheets

The player sheet records each player's match:
- Minutes played and whether the player started; at most 11 starters.
- Goals and assists. An assist is the final pass or action that leads directly to a goal.
- Optional counts: shots, shots on target, passes, passes completed, progressive passes, dribbles, successful dribbles, duels, duels won, recoveries, interceptions, tackles and turnovers.

Rules that keep the sheet honest:
- A completed count never exceeds its attempts (shots on target within shots, passes completed within passes, successful dribbles within dribbles, duels won within duels); the app checks this.
- Goals credited to players cannot exceed the team's score.
- Leave an optional count empty unless someone counted it for that player for all of their minutes.
- Choose a few counts linked to the focus rather than trying to count everything live.

For U8 to U12, minutes and starts matter most because they show whether playing time is fair. Individual numbers are for staff planning, never for ranking children.

## Tagging events on the 3x3 grid

The pitch is divided into nine zones seen from our own goal. DEF is our defensive third, MID the middle third and ATT the opponent's third; LEFT and RIGHT are as our players face the opponent's goal. So DEF_LEFT is our left-back's zone, and ATT_RIGHT is where our right winger attacks. Opponent events use the same view: a shot conceded from inside our penalty area is tagged DEF_CENTRE.

Tag each event with the minute, the period, the event type, the zone and, when known, the player:
- Goals and shots: GOAL or SHOT in the zone the shot was taken from, and GOAL_CONCEDED or SHOT_CONCEDED for the opponent.
- Chances: CHANCE_CREATED when our pass or action gives a teammate a clear chance to score, even without a shot; CHANCE_CONCEDED for the opponent.
- Turnovers and recoveries: TURNOVER or RECOVERY in the zone where the ball was lost or won.
- Press wins: PRESS_WIN when our pressing directly wins the ball, by the presser or the covering player; other regains are tagged as recoveries.
- Fouls and cards: FOUL for a foul we commit, FOUL_WON for one against us, and CARD_YELLOW or CARD_RED with the player.
- Substitutions: SUBSTITUTION with the player coming on, and a note naming the player going off.
- Set pieces: SET_PIECE_FOR or SET_PIECE_AGAINST in the zone where the corner, free kick, penalty or attacking throw-in was taken.
- Other moments: INJURY with a neutral note, and NOTE for anything else worth remembering.

If you cannot place an event, leave the zone empty; an unzoned event is better than a guessed one. When live tagging was incomplete, write in the match notes which event types were tagged for the whole match, so the review does not read missing tags as zero.

## Writing useful observations

A useful observation describes observable behaviour: what happened, where, when and how often. Compare "Our midfielders received facing our own goal in MID_CENTRE and turned into pressure three times in the first half" with "Midfield was poor". The first can be trained; the second cannot.

Each observation has:
- A category: TECHNICAL for execution of skills, TACTICAL for decisions and positioning, PHYSICAL for speed, endurance and fatigue, PSYCHOLOGICAL for confidence, focus and reactions to mistakes, SOCIAL for communication, teamwork and leadership, and GENERAL for anything else, such as conditions or logistics.
- A severity: LOW for a minor point to note, NORMAL for something to address in the coming weeks, HIGH for a recurring or match-deciding pattern that should shape the next sessions.
- Tags: short, reusable keywords such as build_up, scanning, counter_press, rest_defence or set_pieces. Reuse existing tags so patterns can be found; the app joins words with underscores and accepts up to 12 tags.
- Links to the player, match or training session when relevant.

Write about behaviour, never about a child's character. Keep medical details and welfare concerns out of observations and report them to the welfare officer instead.

## Youth-appropriate feedback

- Straight after the match, keep it short and positive: effort, one thing that went well and one thing to work on.
- Give detailed feedback at the next session, once emotions have settled.
- Ask before telling: "What went well? What would you do differently?"
- Give individual feedback privately, and team feedback about patterns, never blaming individuals in front of the group.
- Link feedback to training: "On Tuesday we will practise finding the free player."
- In U16 video sessions, use short clips with good and poor examples, and let players lead part of the analysis.

## Spotting patterns across matches

One match can mislead. Before drawing conclusions, look across several matches, ideally three to five. Use the zone summary to see where turnovers, recoveries and shots conceded cluster, compare halves, and read the numbers together with observations and video. Consider the context: opponent level, weather, pitch conditions and missing players. For the U16, follow PPDA, high regains and counter-press regains as trends rather than single-match verdicts.

## Turning findings into training objectives

Move from finding to training in five steps:
- Finding: what the data and observations show. Hypothetical example: three of six tagged turnovers in a match were in MID_CENTRE, and an observation says midfielders rarely scan before receiving.
- Likely cause: midfielders receive facing their own goal because support angles are poor and they do not check their shoulders.
- Objective, written as observable behaviour: "Midfielders scan before receiving and support at an angle so they can play forward."
- Session: choose activities from the U12 or U14–U16 handbooks, or the receiving and playing through pressure document, and set the load for the week.
- Measure: decide how you will know it worked, for example fewer MID_CENTRE turnovers and more progressive passes over the next three matches.

Work on one or two objectives at a time and review them after every match.

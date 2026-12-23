---
id: tarification
titre: Fonctionnement de la tarification au Centre de plongée du Pradet
index: Prix d’une plongée ou d’un carnet, crédit et débits en euros, tarifs des membres actifs et de leurs invités.
categories: [carnet, paiement]
liens_vpdive: [paiements, tarifs]
---

## Réponse adhérent

Les plongées à la carte sont réservées aux adhérents à jour de leur licence. Le baptême est à part : 65 €, sans adhésion ni licence.

Le prix d'une plongée dépend de ton niveau et de ta carte de plongées :

| Ton cas | Prix d'une plongée | Comment elle est réglée |
|---|---|---|
| Niveau 1 et 2, sans carte | 37 € | en ligne, à l'inscription |
| Niveau 3 et plus, sans carte | 32 € | en ligne, à l'inscription |
| Niveau 1 et 2, avec une carte de 10 de ton niveau | 30 € | débitée de ta carte |
| Niveau 3 et plus, avec une carte de 10 de ton niveau | 25 € | débitée de ta carte |
| Niveau 1 et 2, avec une carte de 5 de ton niveau | 33 € | débitée de ta carte |
| Niveau 3 et plus, avec une carte de 5 de ton niveau | 27 € | débitée de ta carte |

Une carte crédite un montant sur ton compte VPDive, et chaque plongée en retire son prix :

| Carte | Prix | Montant crédité | Soit par plongée |
|---|---|---|---|
| 5 plongées, niveau 1 et 2 | 165 € | 150 € | 33 € |
| 10 plongées, niveau 1 et 2 | 300 € | 300 € | 30 € |
| 5 plongées, niveau 3 et plus | 135 € | 125 € | 27 € |
| 10 plongées, niveau 3 et plus | 250 € | 250 € | 25 € |

La carte de 5 coûte un peu plus que ce qu'elle crédite : c'est l'écart de prix avec la carte de 10.

Dans VPDive, ce qu'il reste sur ta carte s'affiche en négatif sous « reste à payer ». Ce n'est pas une dette mais ton avoir, comme l'explique la fiche « Mon carnet affiche un montant négatif en « reste à payer » ».

```mermaid
flowchart TD
  accTitle: Le prix de ta plongée
  accDescr: Les plongées à la carte sont réservées aux adhérents à jour de leur licence, le baptême est à part à 65 €. Avec une carte de plongées de ton niveau, une plongée est débitée de ta carte : avec une carte de 10, 30 € en niveau 1 et 2 et 25 € en niveau 3 et plus ; avec une carte de 5, 33 € et 27 €. Sans carte, elle coûte 37 € en niveau 1 et 2 et 32 € en niveau 3 et plus, payés en ligne.
  inscription([Tu t'inscris à une plongée]) --> adherent{Adhérent à jour<br/>de ta licence ?}
  adherent -- non --> refus[Plongées réservées aux adhérents<br/>baptême à part : 65 €]
  adherent -- oui --> carte{Une carte de plongées<br/>de ton niveau ?}
  carte -- oui --> avec[Niveau 1 et 2 : 30 € ou 33 €<br/>Niveau 3 et plus : 25 € ou 27 €<br/>carte de 10 ou de 5]
  carte -- non --> sans[Niveau 1 et 2 : 37 €<br/>Niveau 3 et plus : 32 €<br/>payés en ligne]
```

## Procédure résolveur

1. Dans VPDive, chaque activité porte deux produits, « Plongée unitaire N1 et N2 » et « Plongée unitaire N3 et + ». Depuis le 21/12/2026, leur prix par défaut est le tarif adhérent sans carte : 37 € et 32 € (baptême : 65 €).
2. Avec une carte de son niveau, un plan tarifaire remplace ce prix : 30 € en niveau 1 et 2 et 25 € en niveau 3 et plus avec une Carte 10, 33 € et 27 € avec une Carte 5.
3. VPDive débite le montant, en argent ou sur la carte.

Les membres actifs sont les adhérents du groupe « Membres actifs » de VPDive, que la liste des membres donne dans sa colonne « Organisation ». Le statut court du 1er janvier au 31 décembre. Un membre actif qui n'a pas le carnet de son régime paie comme tout adhérent.

Jusqu'au 31/12/2026, ancien régime : « Carte 10 plongées niveau 3 et + » vendue 220 € à un membre actif (la carte crédite quand même 250 €), puis 0 € chacune de ses propres plongées.

À partir du 01/01/2027 :

- le membre actif achète en boutique « Carnet membre actif 2027 », 280 €, un seul, réservé à la section ;
- ses propres plongées sont alors à 0 € ;
- l'avoir de 250 € créé par l'ancien forfait est annulé : il ne correspond à aucun argent versé ;
- l'avoir d'une carte payée 250 € au prix normal reste dû et se consomme au tarif carte.

Invités d'un membre actif : le membre actif achète lui-même le produit en boutique et le règle.

| Produit | Prix |
|---|---|
| Baptême unitaire invité de membre actif | 40 € |
| Plongée unitaire invité de membre actif | 25 € |

Pour un non-actif, ces produits et le carnet membre actif s'affichent à 9 999 € : c'est le verrou, pas un prix.

Quand la liste des membres n'a pas de colonne « Organisation », les données ne permettent pas de savoir qui est membre actif.

Anomalies à repérer :

- un montant débité hors de la grille, par exemple 2 €, ou 50 € sur une carte ;
- une plongée d'un membre actif, pour lui-même, débitée à plus de 0 € alors qu'il a le carnet de son régime ;
- un invité de membre actif facturé hors de son prix ;
- une carte vendue 220 € à un adhérent qui n'est pas dans « Membres actifs » ;
- la condition « a acheté la carte » reste vraie quand la carte est vide ou date d'une saison passée, donc l'adhérent garde le tarif carnet. C'est un trou de configuration, à signaler au trésorier.

Pour vérifier et corriger :

1. Pour savoir sur quelle carte une plongée a été débitée : le bloc « Cartes VPDive » de la demande liste chaque carte avec chaque débit (sortie, date, montant, qui, quand). Pour vérifier un total partiel ou corriger, page Paiements de VPDive : filtrer sur l'adhérent, déplier le panier de la carte, survoler le « i » ; la date de la ligne est celle de l'inscription.
2. Pour corriger un débit : sur la ligne « Reste à payer » de la carte, « Actions », « Modifier le montant », avec un commentaire qui dit pourquoi.
